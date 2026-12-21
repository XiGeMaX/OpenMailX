package oauthwindow

import (
	"errors"
	"fmt"
	"os/exec"
	"time"
)

const browserLaunchGrace = 500 * time.Millisecond

type executableLookup func(string) (string, error)
type browserCommandFactory func(provider, authorizationURL string) *exec.Cmd

func startBrowserCommand(command *exec.Cmd, grace time.Duration) error {
	if command == nil {
		return errors.New("browser launcher command is missing")
	}
	if err := command.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() {
		done <- command.Wait()
	}()

	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case err := <-done:
		if err != nil {
			return fmt.Errorf("browser launcher exited with an error: %w", err)
		}
		return nil
	case <-timer.C:
		return nil
	}
}

func launchFirstBrowser(
	candidates []string,
	authorizationURL string,
	lookup executableLookup,
	commandFor browserCommandFactory,
	grace time.Duration,
) error {
	var lastErr error
	for _, candidate := range candidates {
		provider, err := lookup(candidate)
		if err != nil {
			continue
		}
		if err := startBrowserCommand(commandFor(provider, authorizationURL), grace); err != nil {
			lastErr = err
			continue
		}
		return nil
	}
	if lastErr != nil {
		return lastErr
	}
	return exec.ErrNotFound
}
