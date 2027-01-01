package db

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestNewPostgresClient tests the constructor
func TestNewPostgresClient(t *testing.T) {
	// This is a basic unit test that doesn't require a real DB
	// In a real scenario, you'd use a mock or test container

	// For now, just test that nil is handled gracefully
	var pool *pgxpool.Pool
	client := NewPostgresClient(pool, "all-MiniLM-L6-v2")
	assert.NotNil(t, client)
}

// MockPostgresClient is a simple mock for testing
type MockPostgresClient struct {
	notes []*Note
	links []*Link
}

func NewMockPostgresClient() *MockPostgresClient {
	return &MockPostgresClient{
		notes: make([]*Note, 0),
		links: make([]*Link, 0),
	}
}

func (m *MockPostgresClient) GetNotes(ctx context.Context, filter NotesFilter) ([]*Note, []*Link, error) {
	if filter.RootID == "" || filter.Depth <= 0 {
		return m.notes, m.links, nil
	}
	// Simple mock implementation
	if len(m.notes) > 0 {
		return m.notes[:1], m.links, nil
	}
	return m.notes, m.links, nil
}

func (m *MockPostgresClient) GetEmbeddings(ctx context.Context, noteIDs []string) (map[string][]float32, error) {
	return make(map[string][]float32), nil
}

func (m *MockPostgresClient) GetEmbeddingStates(ctx context.Context, noteIDs []string) ([]EmbeddingState, error) {
	return []EmbeddingState{}, nil
}

func (m *MockPostgresClient) GetNoteNeighbors(ctx context.Context, filter NotesFilter, noteID string, depth int) ([]*Neighbor, error) {
	return nil, nil
}

func (m *MockPostgresClient) GetShortestPath(ctx context.Context, filter NotesFilter, fromID, toID string) ([]string, int, float64, error) {
	return nil, 0, 0, nil
}

func (m *MockPostgresClient) GetRecommendationCandidates(ctx context.Context, filter NotesFilter, noteID string, depth, limit int) ([]*RecommendationCandidate, error) {
	return nil, nil
}

func (m *MockPostgresClient) RefreshClosureView(ctx context.Context) error {
	return nil
}

func (m *MockPostgresClient) GetNoteOwnerIDs(ctx context.Context) ([]string, error) {
	return []string{}, nil
}

func (m *MockPostgresClient) GetNoteKeywords(ctx context.Context, noteIDs []string) ([]NoteKeyword, error) {
	return []NoteKeyword{}, nil
}

func (m *MockPostgresClient) GetClusterNames(ctx context.Context, scope string) (map[string]string, error) {
	return map[string]string{}, nil
}

func (m *MockPostgresClient) SetClusterName(ctx context.Context, scope, clusterID, name string) error {
	return nil
}

func (m *MockPostgresClient) AddNote(note *Note) {
	m.notes = append(m.notes, note)
}

func (m *MockPostgresClient) AddLink(link *Link) {
	m.links = append(m.links, link)
}

// TestMockPostgresClient tests the mock implementation
func TestMockPostgresClient(t *testing.T) {
	ctx := context.Background()
	mock := NewMockPostgresClient()

	// Add test data
	mock.AddNote(&Note{ID: "1", Title: "Test Note"})
	mock.AddNote(&Note{ID: "2", Title: "Another Note"})
	mock.AddLink(&Link{Source: "1", Target: "2", LinkType: "reference", Weight: 1.0})

	// Test GetNotes with no root ID (should return all)
	notes, links, err := mock.GetNotes(ctx, NotesFilter{})
	require.NoError(t, err)
	assert.Len(t, notes, 2)
	assert.Len(t, links, 1)

	// Test GetNotes with root ID (depth limited)
	notes, links, err = mock.GetNotes(ctx, NotesFilter{RootID: "1", Depth: 1})
	require.NoError(t, err)
	assert.Len(t, notes, 1)
	assert.Len(t, links, 1)
}
