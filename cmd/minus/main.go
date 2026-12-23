// Command minus runs the proxy of package minus between a client and etcd.
//
// It exists so that the proxy can be put in front of a real etcd from the command line. If its flags
// pointed it at the wrong place, a run could go around the proxy or reach another etcd.
package main

import (
	"flag"
	"log"
	"net"
	"os"
	"strings"

	"github.com/abd-ulbasit/etcd-minus-one/internal/minus"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:21791", "address to serve on")
	target := flag.String("etcd", "127.0.0.1:21790", "address of the real etcd")
	// Not -log: that name is kept for the message log that comes later.
	path := flag.String("requests", "requests.log", "file for one line per request")
	flag.Parse()
	if flag.NArg() > 0 {
		log.Fatalf("reading the command line: these arguments would be ignored: %s", strings.Join(flag.Args(), " "))
	}

	requests, err := os.Create(*path)
	if err != nil {
		log.Fatalf("creating the request log: %v", err)
	}
	server, err := minus.New(*target, requests)
	if err != nil {
		log.Fatal(err)
	}
	listener, err := net.Listen("tcp", *listen)
	if err != nil {
		log.Fatalf("listening on %s: %v", *listen, err)
	}
	log.Fatal(server.Serve(listener))
}
