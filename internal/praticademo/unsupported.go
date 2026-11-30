//go:build !windows || !amd64

package praticademo

func OpenUI() (UI, error) { return nil, errHelperUnavailable }
