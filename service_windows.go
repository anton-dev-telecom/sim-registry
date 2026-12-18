package main

import (
	"context"
	"log"
	"os"

	"golang.org/x/sys/windows/svc"

	"registry3/internal/core"
	"registry3/internal/server"
)

type runner struct{}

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
