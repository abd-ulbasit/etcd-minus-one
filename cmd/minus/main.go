// Command minus runs the proxy of package minus between a client and etcd.
//
// It exists so that the proxy can be put in front of a real etcd from the command line. If its flags
// pointed it at the wrong place, or broke something else than they say, a run could go around the
// proxy, reach another etcd or fill a row of the table with the wrong promise.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"

	"google.golang.org/grpc"

	"github.com/abd-ulbasit/etcd-minus-one/internal/breaks"
	"github.com/abd-ulbasit/etcd-minus-one/internal/minus"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

func main() {
	o, err := parse(os.Args[1:])
	if errors.Is(err, flag.ErrHelp) {
		return
	}
	if err != nil {
		log.Fatal(err)
	}
	if err := run(o); err != nil {
		log.Fatal(err)
	}
}

// run serves until SIGTERM or Ctrl-C, then stops and finishes the message log.
func run(o options) error {
	// Before the port opens, so that no signal can end the program without its end line.
	stopping, done := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer done()
	requests, err := os.Create(o.requests)
	if err != nil {
		return fmt.Errorf("creating the request log: %w", err)
	}
	config := minus.Options{Etcd: o.etcd, Requests: requests, Format2: true}
	if o.flag != nil {
		config.Break = breaks.New(*o.flag)
	}
	if o.log != "" {
		if config.Log, err = createLog(o); err != nil {
			return err
		}
	}
	server, err := minus.New(config)
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", o.listen)
	if err != nil {
		return fmt.Errorf("listening on %s: %w", o.listen, err)
	}
	log.Printf("listening on %s", listener.Addr())
	return serve(stopping, o, server, listener, config.Log)
}

// serve serves on listener until stopping is done. messages is the message log, or nil.
func serve(stopping context.Context, o options, server *grpc.Server, listener net.Listener, messages *record.Writer) error {
	failed := make(chan error, 1)
	go func() { failed <- server.Serve(listener) }()
	select {
	case err := <-failed:
		return fmt.Errorf("serving on %s: %w", o.listen, err) // without an end line: there is a hole
	case <-stopping.Done():
	}
	server.Stop() // returns once every stream has written its close line
	if messages == nil {
		return nil
	}
	if err := messages.End(); err != nil {
		return fmt.Errorf("finishing the message log %s: %w", o.log, err)
	}
	return nil
}

// createLog starts the message log. The file is not buffered, so what a killed minus wrote is there.
func createLog(o options) (*record.Writer, error) {
	file, err := os.Create(o.log)
	if err != nil {
		return nil, fmt.Errorf("creating the message log: %w", err)
	}
	var settings []debug.BuildSetting
	if build, ok := debug.ReadBuildInfo(); ok {
		settings = build.Settings
	}
	return record.NewWriter(file, record.MinusFile, o.runLine(commitFrom(settings)))
}
