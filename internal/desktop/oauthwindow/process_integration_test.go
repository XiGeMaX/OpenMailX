package oauthwindow

import (
	"os"
	"testing"
	"time"
)

func TestAppWindowProcessCanBeTerminated(t *testing.T) {
	browserPath := os.Getenv("OPENMAILX_TEST_CHROMIUM_BROWSER")
	if browserPath == "" {
		t.Skip("set OPENMAILX_TEST_CHROMIUM_BROWSER to run the browser window integration test")
	}
	process, err := startAppWindow(
		browserPath,
		t.TempDir(),
		"data:text/html,<title>OpenMailX authorization window test</title>",
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { terminateProcess(process) })
	if !processAlive(process) {
		t.Fatal("browser window process exited before the test started")
	}
	if err := terminateProcessAndWait(process); err != nil {
		t.Fatal(err)
	}
}

func terminateProcessAndWait(process windowProcess) error {
	if err := process.terminate(); err != nil {
		return err
	}
	deadline := time.Now().Add(5 * time.Second)
	for processAlive(process) && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if processAlive(process) {
		return os.ErrDeadlineExceeded
	}
	return nil
}
