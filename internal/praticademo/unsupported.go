//go:build !windows || !amd64

package praticademo

import "errors"

func RunDemo(_ func(string) (func(), error), _ func(string) bool) (string, error) {
	return "", errors.New("pratica_requires_windows_amd64")
}

func VerifyStandby() (string, error) {
	return "", errors.New("pratica_requires_windows_amd64")
}
