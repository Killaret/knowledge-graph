package postgres

import (
	"testing"

	"github.com/google/uuid"
)

func TestLinkPairAdvisoryLockKeyIsUnordered(t *testing.T) {
	a := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	b := uuid.MustParse("00000000-0000-0000-0000-000000000002")
	if linkPairAdvisoryLockKey(a, b) != linkPairAdvisoryLockKey(b, a) {
		t.Fatal("the pair lock key must not depend on link direction")
	}
}

func TestLinkPairAdvisoryLockKeySeparatesPairs(t *testing.T) {
	a := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	b := uuid.MustParse("00000000-0000-0000-0000-000000000002")
	c := uuid.MustParse("00000000-0000-0000-0000-000000000003")
	if linkPairAdvisoryLockKey(a, b) == linkPairAdvisoryLockKey(a, c) {
		t.Fatal("different fixture pairs must not share the deterministic lock key")
	}
}
