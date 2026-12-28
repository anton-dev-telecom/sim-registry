package main

import (
	"context"
	"log"
	"os"

	"golang.org/x/sys/windows/svc"

	"github.com/anton-dev-telecom/sim-registry/internal/core"
	"github.com/anton-dev-telecom/sim-registry/internal/server"
)

type runner struct{}

// Execute implements svc.Handler for the Windows Service Control Manager.
// It starts server.Serve in a goroutine, reports SCM status transitions, and
// cancels the server context on Stop or Shutdown. The returned uint32 is the
// process exit code (1 if the server terminated with an error).
func (runner) Execute(_ []string, in <-chan svc.ChangeRequest, out chan<- svc.Status) (bool, uint32) {
	out <- svc.Status{State: svc.StartPending}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- server.Serve(ctx, assets) }()
	out <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	for {
		select {
		case c := <-in:
			switch c.Cmd {
			case svc.Interrogate:
				out <- c.CurrentStatus
			case svc.Stop, svc.Shutdown:
				out <- svc.Status{State: svc.StopPending}
				cancel()
			}
		case e := <-done:
			if e != nil {
				log.Print(e)
				return false, 1
			}
			return false, 0
		}
	}
}

// service detects whether the process was started by the Windows Service
// Control Manager. When running as a service it appends logs to service.log
// (mode 0600) and blocks in svc.Run until the service stops, returning true.
// When run interactively it returns false so main continues normally.
func service() bool {
	b, e := svc.IsWindowsService()
	core.Check(e)
	if b {
		f, e := os.OpenFile("service.log", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
		if e == nil {
			log.SetOutput(f)
		}
		core.Check(svc.Run("SimRegister", runner{}))
	}
	return b
}
