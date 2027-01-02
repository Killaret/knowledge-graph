package api

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	graphservice "knowledge-graph-graph-service/proto"
)

type captureFullLayoutStream struct {
	grpc.ServerStream
	ctx    context.Context
	chunks []*graphservice.LayoutChunk
}

func (s *captureFullLayoutStream) Send(chunk *graphservice.LayoutChunk) error {
	s.chunks = append(s.chunks, chunk)
	return nil
}

func (s *captureFullLayoutStream) Context() context.Context {
	return s.ctx
}

func TestGetFullLayoutCacheIsProtocolSeparated(t *testing.T) {
	mockDB := &mockPostgresClient{}
	c, mr := newTestCache(t)
	t.Cleanup(mr.Close)
	notes, links := clusteredPair()
	mockDB.On("GetNotes", mock.Anything, mock.Anything).Return(notes, links, nil)
	expectClusteringReads(mockDB)

	service := NewGraphService(mockDB, c, 1000, 2, 100)
	stream := &captureFullLayoutStream{ctx: context.Background()}

	err := service.GetFullLayout(&graphservice.FullLayoutRequest{UserId: "test-user", Limit: 0}, stream)
	require.NoError(t, err)
	require.NotEmpty(t, stream.chunks)

	// The gRPC contract has no cluster metadata. It must keep its own cache
	// namespace instead of writing an unclustered layout under the HTTP key.
	httpCached, _, httpErr := c.LoadFullLayout(context.Background(), "test-user")
	assert.Nil(t, httpCached)
	assert.Error(t, httpErr)

	grpcCached, _, grpcErr := c.LoadFullLayoutGRPC(context.Background(), "test-user")
	require.NoError(t, grpcErr)
	require.NotNil(t, grpcCached)
	assert.Empty(t, grpcCached.Clusters)
}
