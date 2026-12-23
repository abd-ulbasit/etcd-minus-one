// Command recorder is a gRPC proxy between a client and etcd. It passes every message on unchanged
// and writes one line per request that says its kind and shape, never a key or a stored value.
//
// It exists so that we can say which requests Kubernetes makes, and so that later there is one place
// to stand between the two. If it changed, dropped or reordered a message, every result built on it
// would be about the proxy and not about etcd. If it mislabelled a request, the committed request
// list would promise the wrong thing.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"math"
	"net"
	"os"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/keepalive"
	"google.golang.org/grpc/metadata"
)

// rawCodec hands messages over as the bytes that came off the wire, so nothing is re-encoded.
type rawCodec struct{}

func (rawCodec) Marshal(v any) ([]byte, error) { return *v.(*[]byte), nil }
func (rawCodec) Unmarshal(data []byte, v any) error {
	*v.(*[]byte) = append([]byte(nil), data...)
	return nil
}
func (rawCodec) Name() string { return "proto" }

type recorder struct {
	etcd *grpc.ClientConn
	mu   sync.Mutex
	log  io.Writer
}

func (r *recorder) record(method string, request []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, err := fmt.Fprintln(r.log, shape(method, request))
	return err
}

// forward carries one call, unary or streaming, in both directions.
func (r *recorder) forward(_ any, client grpc.ServerStream) error {
	method, ok := grpc.MethodFromServerStream(client)
	if !ok {
		return errors.New("call without a method name")
	}
	md, _ := metadata.FromIncomingContext(client.Context())
	ctx, cancel := context.WithCancel(metadata.NewOutgoingContext(client.Context(), md.Copy()))
	defer cancel()
	etcd, err := r.etcd.NewStream(ctx, &grpc.StreamDesc{ServerStreams: true, ClientStreams: true}, method)
	if err != nil {
		return err
	}
	go r.requests(method, client, etcd, cancel)

	for first := true; ; first = false {
		var response []byte
		err := etcd.RecvMsg(&response)
		if first {
			header, headerErr := etcd.Header()
			if headerErr == nil && len(header) > 0 {
				if err := client.SetHeader(header); err != nil {
					return err
				}
			}
		}
		if err != nil {
			client.SetTrailer(etcd.Trailer())
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err // the status etcd sent, passed on as it is
		}
		if err := client.SendMsg(&response); err != nil {
			return err
		}
	}
}

// requests copies what the client sends to etcd until the client is done.
func (r *recorder) requests(method string, client grpc.ServerStream, etcd grpc.ClientStream, cancel func()) {
	for {
		var request []byte
		if err := client.RecvMsg(&request); err != nil {
			if !errors.Is(err, io.EOF) || etcd.CloseSend() != nil {
				cancel()
			}
			return
		}
		if err := r.record(method, request); err != nil {
			log.Fatalf("writing the request log: %v", err) // a log with holes is worse than none
		}
		if err := etcd.SendMsg(&request); err != nil {
			return // the receiving side reports why
		}
	}
}

// newServer builds the proxy in front of the etcd at target.
func newServer(target string, out io.Writer) (*grpc.Server, error) {
	conn, err := grpc.NewClient(target,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultCallOptions(grpc.ForceCodec(rawCodec{}), grpc.MaxCallRecvMsgSize(math.MaxInt32)))
	if err != nil {
		return nil, fmt.Errorf("connecting to etcd at %s: %w", target, err)
	}
	r := &recorder{etcd: conn, log: out}
	return grpc.NewServer(
		grpc.ForceServerCodec(rawCodec{}),
		grpc.UnknownServiceHandler(r.forward),
		grpc.MaxRecvMsgSize(math.MaxInt32),
		// etcd allows a ping every 5 seconds. The gRPC default would cut off a client that etcd accepts.
		grpc.KeepaliveEnforcementPolicy(keepalive.EnforcementPolicy{MinTime: 5 * time.Second}),
	), nil
}

func main() {
	listen := flag.String("listen", "127.0.0.1:21791", "address to serve on")
	target := flag.String("etcd", "127.0.0.1:21790", "address of the real etcd")
	logPath := flag.String("log", "requests.log", "file for one line per request")
	flag.Parse()

	out, err := os.Create(*logPath)
	if err != nil {
		log.Fatalf("creating the request log: %v", err)
	}
	server, err := newServer(*target, out)
	if err != nil {
		log.Fatal(err)
	}
	listener, err := net.Listen("tcp", *listen)
	if err != nil {
		log.Fatalf("listening on %s: %v", *listen, err)
	}
	log.Fatal(server.Serve(listener))
}
