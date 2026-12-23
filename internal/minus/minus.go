// Package minus is a gRPC proxy between a client and etcd. It passes every message on unchanged
// and writes one line per request that says its kind and shape, never a key or a stored value.
//
// It exists to be the one place that stands between the two, so that later we can break one promise
// there. If it changed, dropped or reordered a message on its own, every result built on it would be
// about the proxy and not about etcd.
package minus

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/keepalive"
	"google.golang.org/grpc/metadata"

	"github.com/abd-ulbasit/etcd-minus-one/internal/shape"
)

// rawCodec hands messages over as the bytes that came off the wire, so nothing is re-encoded.
type rawCodec struct{}

func (rawCodec) Marshal(v any) ([]byte, error) { return *v.(*[]byte), nil }
func (rawCodec) Unmarshal(data []byte, v any) error {
	*v.(*[]byte) = append([]byte(nil), data...)
	return nil
}
func (rawCodec) Name() string { return "proto" }

type proxy struct {
	etcd *grpc.ClientConn
	mu   sync.Mutex
	log  io.Writer
}

func (p *proxy) record(method string, request []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	_, err := fmt.Fprintln(p.log, shape.Of(method, request))
	return err
}

// forward carries one call, unary or streaming, in both directions.
func (p *proxy) forward(_ any, client grpc.ServerStream) error {
	method, ok := grpc.MethodFromServerStream(client)
	if !ok {
		return errors.New("call without a method name")
	}
	md, _ := metadata.FromIncomingContext(client.Context())
	ctx, cancel := context.WithCancel(metadata.NewOutgoingContext(client.Context(), md.Copy()))
	defer cancel()
	etcd, err := p.etcd.NewStream(ctx, &grpc.StreamDesc{ServerStreams: true, ClientStreams: true}, method)
	if err != nil {
		return err
	}
	go p.requests(method, client, etcd, cancel)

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
func (p *proxy) requests(method string, client grpc.ServerStream, etcd grpc.ClientStream, cancel func()) {
	for {
		var request []byte
		if err := client.RecvMsg(&request); err != nil {
			if !errors.Is(err, io.EOF) || etcd.CloseSend() != nil {
				cancel()
			}
			return
		}
		if err := p.record(method, request); err != nil {
			log.Fatalf("writing the request log: %v", err) // a log with holes is worse than none
		}
		if err := etcd.SendMsg(&request); err != nil {
			return // the receiving side reports why
		}
	}
}

// New builds the proxy in front of the etcd at target. It writes the shape of each request to requests.
// If that write fails it ends the program.
func New(target string, requests io.Writer) (*grpc.Server, error) {
	conn, err := grpc.NewClient(target,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultCallOptions(grpc.ForceCodec(rawCodec{}), grpc.MaxCallRecvMsgSize(math.MaxInt32)))
	if err != nil {
		return nil, fmt.Errorf("connecting to etcd at %s: %w", target, err)
	}
	p := &proxy{etcd: conn, log: requests}
	return grpc.NewServer(
		grpc.ForceServerCodec(rawCodec{}),
		grpc.UnknownServiceHandler(p.forward),
		grpc.MaxRecvMsgSize(math.MaxInt32),
		// etcd allows a ping every 5 seconds. The gRPC default would cut off a client that etcd accepts.
		grpc.KeepaliveEnforcementPolicy(keepalive.EnforcementPolicy{MinTime: 5 * time.Second}),
	), nil
}
