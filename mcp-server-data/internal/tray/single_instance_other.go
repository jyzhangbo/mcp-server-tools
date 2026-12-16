//go:build !windows

package tray

func AcquireSingleInstance(_, _ string) (func(), bool) {
	return func() {}, false
}
