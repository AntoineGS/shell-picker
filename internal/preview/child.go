package preview

import (
	"io"
	"time"

	"github.com/AntoineGS/shell-picker/internal/process"
)

func externalProcessSpec(executable string, arguments, environment []string, stdout, stderr io.Writer) process.Spec {
	return process.Spec{Path: executable, Args: arguments, Env: environment, Stdout: stdout, Stderr: stderr,
		Containment: process.ContainmentInheritTree, WaitDelay: time.Second}
}

func waitConverter(wait <-chan error, ticks <-chan time.Time, temp *converterArtifact, session *renderSession) (error, error) {
	for {
		select {
		case err := <-wait:
			return err, nil
		case <-ticks:
			if size, err := temp.Size(); err == nil && size > maxCachedArtifactBytes {
				_ = temp.Cleanup()
				_ = session.killTree()
				<-wait
				_ = temp.Cleanup()
				return nil, session.terminal(ErrArtifactLimit)
			}
		}
	}
}

// killTree kills the retained tree at most once per session. Polling kills a
// converter before waiting for it, so the terminal cleanup that follows must
// not repeat the kill.
func (session *renderSession) killTree() error {
	if session.tree == nil || session.killed {
		return session.killErr
	}
	session.killed = true
	session.killErr = session.tree.KillTree()
	return session.killErr
}
