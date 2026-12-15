//go:build !windows

package tray

type Callbacks struct {
	OnShow      func()
	OnQuit      func()
	StatusLabel func() string
}

func Start(_ []byte, _ string, _ Callbacks) (func(), error) {
	return func() {}, nil
}
