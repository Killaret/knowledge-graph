package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestPlanScopes(t *testing.T) {
	tests := []struct {
		name            string
		ownerIDs        []string
		includeSkipAuth bool
		explicit        string
		want            []string
	}{
		{
			name:     "explicit scope wins over enumeration",
			ownerIDs: []string{"user-1", "user-2"},
			explicit: "public",
			want:     []string{"public"},
		},
		{
			name:     "all owners plus public by default",
			ownerIDs: []string{"user-2", "user-1"},
			want:     []string{"user-1", "user-2", "public"},
		},
		{
			name:            "skip-auth scope only in SKIP_AUTH deployments",
			ownerIDs:        []string{"user-1"},
			includeSkipAuth: true,
			want:            []string{"user-1", "public", "skip-auth"},
		},
		{
			name:     "public is covered even with no notes at all",
			ownerIDs: []string{},
			want:     []string{"public"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, planScopes(tt.ownerIDs, tt.includeSkipAuth, tt.explicit))
		})
	}
}
