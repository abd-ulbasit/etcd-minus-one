package main

import (
	"bytes"
	"context"
	"io"
	"net"
	"slices"
	"testing"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

func serve(t *testing.T, s *grpc.Server) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go s.Serve(l)
	t.Cleanup(s.Stop)
	return l.Addr().String()
}

// A stand-in for etcd that sends a header, answers each message with the same bytes, then ends with
// a trailer and an error status.
func echoThenFail(_ any, s grpc.ServerStream) error {
	if err := s.SetHeader(metadata.Pairs("store-header", "h")); err != nil {
		return err
	}
	s.SetTrailer(metadata.Pairs("store-trailer", "t"))
	for {
		var m []byte
		if err := s.RecvMsg(&m); err == io.EOF {
			return status.Error(codes.OutOfRange, "from the store")
		} else if err != nil {
			return err
		}
		if err := s.SendMsg(&m); err != nil {
			return err
		}
	}
}

func TestPassesAnswersOnUnchanged(t *testing.T) {
	store := serve(t, grpc.NewServer(grpc.ForceServerCodec(rawCodec{}), grpc.UnknownServiceHandler(echoThenFail)))
	var log bytes.Buffer
	proxy, err := newServer(store, &log)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := grpc.NewClient(serve(t, proxy), grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultCallOptions(grpc.ForceCodec(rawCodec{})))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	stream, err := conn.NewStream(context.Background(), &grpc.StreamDesc{ServerStreams: true, ClientStreams: true}, "/etcdserverpb.KV/Range")
	if err != nil {
		t.Fatal(err)
	}
	// Field 1000 is unknown to RangeRequest: a proxy that re-encoded the message could lose or move it.
	sent := append([]byte{0xc0, 0x3e, 0x01}, mustMarshal(t, &pb.RangeRequest{Key: []byte("k")})...)
	var got []byte
	if err := stream.SendMsg(&sent); err != nil {
		t.Fatal(err)
	}
	if err := stream.RecvMsg(&got); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, sent) {
		t.Errorf("bytes changed on the way: sent %x, got back %x", sent, got)
	}
	if err := stream.CloseSend(); err != nil {
		t.Fatal(err)
	}
	err = stream.RecvMsg(&got)
	if status.Code(err) != codes.OutOfRange || status.Convert(err).Message() != "from the store" {
		t.Errorf("status changed on the way: %v", err)
	}
	header, err := stream.Header()
	if err != nil || !slices.Equal(header.Get("store-header"), []string{"h"}) {
		t.Errorf("header lost on the way: %v %v", header, err)
	}
	if trailer := stream.Trailer(); !slices.Equal(trailer.Get("store-trailer"), []string{"t"}) {
		t.Errorf("trailer lost on the way: %v", trailer)
	}
	if log.String() != "KV/Range one-key\n" {
		t.Errorf("log: %q", log.String())
	}
}

func mustMarshal(t *testing.T, m proto.Message) []byte {
	t.Helper()
	b, err := proto.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestShapeKeepsNoKeyOrValue(t *testing.T) {
	txn := &pb.TxnRequest{
		Compare: []*pb.Compare{{Key: []byte("secret-key"), Target: pb.Compare_MOD, TargetUnion: &pb.Compare_ModRevision{ModRevision: 7}}},
		Success: []*pb.RequestOp{{Request: &pb.RequestOp_RequestPut{RequestPut: &pb.PutRequest{Key: []byte("secret-key"), Value: []byte("secret-value")}}}},
		Failure: []*pb.RequestOp{{Request: &pb.RequestOp_RequestRange{RequestRange: &pb.RangeRequest{Key: []byte("secret-key")}}}},
	}
	for _, c := range []struct {
		method  string
		request proto.Message
		want    string
	}{
		{"/etcdserverpb.KV/Txn", txn, "KV/Txn if[mod equal set] then[put] else[get one-key]"},
		{"/etcdserverpb.KV/Range", &pb.RangeRequest{Key: []byte("a"), RangeEnd: []byte("b"), Limit: 500}, "KV/Range range limit"},
		{"/etcdserverpb.KV/Put", &pb.PutRequest{Value: []byte("secret-value")}, "KV/Put (request not described)"},
	} {
		if got := shape(c.method, mustMarshal(t, c.request)); got != c.want {
			t.Errorf("%s: got %q, want %q", c.method, got, c.want)
		}
	}
}
