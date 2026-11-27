package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const companionExe = "omnia-step2.exe"
const maxPackageSize = 32 << 20

var releaseVersion = regexp.MustCompile(`^v(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$`)
var releaseZIP = regexp.MustCompile(`^omnia-step2-(v[0-9.]+)-windows-amd64\.zip$`)
var digestFormat = regexp.MustCompile(`^[0-9a-f]{64}$`)

const (
	errPackageName = "package_name_invalid"
	errPackageHash = "package_checksum_invalid"
	errUnsafeZip   = "package_structure_invalid"
	errPE          = "binary_not_windows_x64"
	errNotFound    = "release_missing_or_corrupt"
)

type releaseMeta struct {
	Version string `json:"version"`
	Archive string `json:"archive_sha256"`
	Binary  string `json:"binary_sha256"`
}

type releaseSelection struct {
	Selected string `json:"selected"`
	Previous string `json:"previous,omitempty"`
}

type releaseStore struct{ root string }

func newReleaseStore(config string) (releaseStore, error) {
	if !localPath(config) {
		return releaseStore{}, errors.New("config_path_not_local")
	}
	return releaseStore{filepath.Join(filepath.Dir(config), "releases")}, nil
}

func readSmall(name string, limit int64) ([]byte, error) {
	f, err := openRegular(name, limit)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if int64(len(data)) > limit {
		return nil, errors.New("file_too_large")
	}
	return data, err
}

func openRegular(name string, limit int64) (*os.File, error) {
	info, err := os.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errors.New("file_invalid")
	}
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) || opened.Size() > limit {
		f.Close()
		return nil, errors.New("file_invalid")
	}
	return f, nil
}

func atomicJSON(dir, name string, value any) error {
	f, err := os.CreateTemp(dir, ".pending-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(value)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(dir, name))
}

func (s releaseStore) withLock(run func() error) error {
	if err := os.MkdirAll(s.root, 0700); err != nil {
		return err
	}
	lock, err := lockInstance(s.root)
	if err != nil {
		return err
	}
	defer lock.Close()
	return run()
}

func (s releaseStore) selection() (releaseSelection, error) {
	var v releaseSelection
	data, err := readSmall(filepath.Join(s.root, "selected.json"), 2048)
	if errors.Is(err, os.ErrNotExist) {
		return v, nil
	}
	if err != nil {
		return v, err
	}
	if json.Unmarshal(data, &v) != nil || !releaseVersion.MatchString(v.Selected) || (v.Previous != "" && (!releaseVersion.MatchString(v.Previous) || v.Previous == v.Selected)) {
		return releaseSelection{}, errors.New("selection_invalid")
	}
	return v, nil
}

func (s releaseStore) metadata(version string) (releaseMeta, error) {
	var meta releaseMeta
	if !releaseVersion.MatchString(version) {
		return meta, errors.New(errNotFound)
	}
	dir := filepath.Join(s.root, version)
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return meta, errors.New(errNotFound)
	}
	data, err := readSmall(filepath.Join(dir, "release.json"), 1024)
	if err != nil || json.Unmarshal(data, &meta) != nil || meta.Version != version || !digestFormat.MatchString(meta.Archive) || !digestFormat.MatchString(meta.Binary) {
		return releaseMeta{}, errors.New(errNotFound)
	}
	return meta, nil
}

func (s releaseStore) versions() ([]string, error) {
	entries, err := os.ReadDir(s.root)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var found []string
	for _, e := range entries {
		if e.IsDir() && releaseVersion.MatchString(e.Name()) {
			if _, err := s.metadata(e.Name()); err == nil {
				found = append(found, e.Name())
			}
		}
	}
	sort.Slice(found, func(i, j int) bool {
		a, b := strings.Split(found[i][1:], "."), strings.Split(found[j][1:], ".")
		for k := range a {
			x, _ := strconv.Atoi(a[k])
			y, _ := strconv.Atoi(b[k])
			if x != y {
				return x > y
			}
		}
		return false
	})
	return found, nil
}

func isWindowsX64(path string) bool {
	f, err := openRegular(path, maxPackageSize)
	if err != nil {
		return false
	}
	defer f.Close()
	var dos [64]byte
	if _, err = f.ReadAt(dos[:], 0); err != nil || string(dos[:2]) != "MZ" {
		return false
	}
	offset := int64(binary.LittleEndian.Uint32(dos[60:64]))
	if offset < 64 || offset > maxPackageSize-26 {
		return false
	}
	var pe [26]byte
	if _, err = f.ReadAt(pe[:], offset); err != nil {
		return false
	}
	chars := binary.LittleEndian.Uint16(pe[22:24])
	return string(pe[:4]) == "PE\x00\x00" && binary.LittleEndian.Uint16(pe[4:6]) == 0x8664 && chars&0x0002 != 0 && chars&0x2000 == 0 && binary.LittleEndian.Uint16(pe[24:26]) == 0x20b
}

func (s releaseStore) verifiedBinary(version string) (string, error) {
	meta, err := s.metadata(version)
	if err != nil {
		return "", err
	}
	path := filepath.Join(s.root, version, companionExe)
	f, err := openRegular(path, maxPackageSize)
	if err != nil {
		return "", errors.New(errNotFound)
	}
	defer f.Close()
	h := sha256.New()
	if n, e := io.Copy(h, io.LimitReader(f, maxPackageSize+1)); e != nil || n > maxPackageSize || hex.EncodeToString(h.Sum(nil)) != meta.Binary || !isWindowsX64(path) {
		return "", errors.New(errNotFound)
	}
	return path, nil
}

func (s releaseStore) choose(version string) error {
	return s.withLock(func() error {
		if _, err := s.verifiedBinary(version); err != nil {
			return err
		}
		sel, err := s.selection()
		if err != nil {
			return err
		}
		if sel.Selected == version {
			return nil
		}
		return atomicJSON(s.root, "selected.json", releaseSelection{version, sel.Selected})
	})
}

func (s releaseStore) rollback() error {
	return s.withLock(func() error {
		sel, err := s.selection()
		if err != nil {
			return err
		}
		if sel.Previous == "" {
			return errors.New("no_previous_release")
		}
		if _, err := s.verifiedBinary(sel.Previous); err != nil {
			return err
		}
		return atomicJSON(s.root, "selected.json", releaseSelection{sel.Previous, sel.Selected})
	})
}

func (s releaseStore) install(archive string) (string, error) {
	base := filepath.Base(archive)
	match := releaseZIP.FindStringSubmatch(base)
	if !localPath(archive) || len(match) != 2 || !releaseVersion.MatchString(match[1]) {
		return "", errors.New(errPackageName)
	}
	version := match[1]
	text, err := readSmall(archive+".sha256", 512)
	if err != nil {
		return "", errors.New(errPackageHash)
	}
	parts := strings.Fields(string(text))
	if len(parts) != 2 || !digestFormat.MatchString(parts[0]) || parts[1] != base {
		return "", errors.New(errPackageHash)
	}
	want := parts[0]
	err = s.withLock(func() error {
		f, err := openRegular(archive, maxPackageSize)
		if err != nil {
			return errors.New(errUnsafeZip)
		}
		defer f.Close()
		// Read one bounded snapshot: subsequent ZIP reads must use the same verified bytes.
		data, err := io.ReadAll(io.LimitReader(f, maxPackageSize+1))
		if err != nil || len(data) > maxPackageSize {
			return errors.New(errUnsafeZip)
		}
		digest := sha256.Sum256(data)
		if hex.EncodeToString(digest[:]) != want {
			return errors.New(errPackageHash)
		}
		r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil || len(r.File) != 1 || r.File[0].Name != companionExe || !r.File[0].Mode().IsRegular() || r.File[0].UncompressedSize64 > maxPackageSize {
			return errors.New(errUnsafeZip)
		}
		if _, err := os.Lstat(filepath.Join(s.root, version)); !errors.Is(err, os.ErrNotExist) {
			return errors.New("release_already_installed")
		}
		tmp, err := os.MkdirTemp(s.root, ".import-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(tmp)
		src, err := r.File[0].Open()
		if err != nil {
			return errors.New(errUnsafeZip)
		}
		defer src.Close()
		path := filepath.Join(tmp, companionExe)
		out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0700)
		if err != nil {
			return err
		}
		h := sha256.New()
		n, e := io.Copy(io.MultiWriter(out, h), io.LimitReader(src, maxPackageSize+1))
		if e == nil {
			e = out.Sync()
		}
		c := out.Close()
		if e != nil || c != nil || n > maxPackageSize || uint64(n) != r.File[0].UncompressedSize64 {
			return errors.New(errUnsafeZip)
		}
		if !isWindowsX64(path) {
			return errors.New(errPE)
		}
		if err = atomicJSON(tmp, "release.json", releaseMeta{version, want, hex.EncodeToString(h.Sum(nil))}); err != nil {
			return err
		}
		return os.Rename(tmp, filepath.Join(s.root, version))
	})
	if err != nil {
		return "", err
	}
	return version, nil
}

func (s releaseStore) launchCandidate() (string, error) {
	sel, err := s.selection()
	if err != nil {
		return "", err
	}
	if sel.Selected == "" {
		return "", errors.New("no_selected_release")
	}
	path, err := s.verifiedBinary(sel.Selected)
	if err != nil && sel.Previous != "" {
		return s.verifiedBinary(sel.Previous)
	}
	return path, err
}

// Never replace or stop a running worker. Fall back only during package
// validation, before a worker could have acquired a lease.
func (s releaseStore) launch(config string) error {
	var cmd *exec.Cmd
	if err := s.withLock(func() error {
		path, err := s.launchCandidate()
		if err != nil {
			return err
		}
		cmd = exec.Command(path, "-config", config)
		configureAgentProcess(cmd)
		cmd.Stderr = os.Stderr
		if err = cmd.Start(); err != nil {
			return errors.New("release_start_failed")
		}
		return nil
	}); err != nil {
		return err
	}
	if cmd.Wait() != nil {
		return errors.New("release_exited_with_error")
	}
	return nil
}
