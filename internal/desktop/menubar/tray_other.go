//go:build !darwin || !cgo

package menubar

func start(Actions) (func(), error) {
	return func() {}, nil
}

func setUnread(int) {}
