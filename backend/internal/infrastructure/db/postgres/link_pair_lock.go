package postgres

import (
	"crypto/sha256"
	"encoding/binary"
	"sort"

	"knowledge-graph/internal/domain/link"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// linkPairAdvisoryLockKey derives the transaction advisory-lock key for an
// unordered note pair. Collisions only serialize unrelated pairs; correctness
// comes from both gamma writes and pair-closing human writes using the same key.
func linkPairAdvisoryLockKey(a, b uuid.UUID) int64 {
	a, b = link.NormalizePair(a, b)
	var payload [32]byte
	copy(payload[:16], a[:])
	copy(payload[16:], b[:])
	sum := sha256.Sum256(payload[:])
	return int64(binary.BigEndian.Uint64(sum[:8]))
}

// lockLinkPair serializes all writes that can open or close the unordered pair.
// The lock is transaction-scoped: the caller must hold it while re-checking and
// writing the pair in the same transaction.
func lockLinkPair(tx *gorm.DB, a, b uuid.UUID) error {
	return tx.Exec("SELECT pg_advisory_xact_lock(?)", linkPairAdvisoryLockKey(a, b)).Error
}

// lockLinkPairs acquires many pair locks in deterministic key order. Bulk
// writers use it so concurrent single-pair writers cannot participate in a
// lock-ordering cycle.
func lockLinkPairs(tx *gorm.DB, pairs [][2]uuid.UUID) error {
	keys := make([]int64, 0, len(pairs))
	seen := make(map[int64]bool, len(pairs))
	for _, pair := range pairs {
		key := linkPairAdvisoryLockKey(pair[0], pair[1])
		if seen[key] {
			continue
		}
		seen[key] = true
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	for _, key := range keys {
		if err := tx.Exec("SELECT pg_advisory_xact_lock(?)", key).Error; err != nil {
			return err
		}
	}
	return nil
}

// pairClosedForGamma reports whether the snapshot read under the pair lock
// already closes the unordered pair for a gamma proposal: either another live
// link in either direction (manual or gamma) or a live rejection for the
// proposed/any type exists. selfID is excluded so updating an existing gamma
// row does not make that row close the pair against itself.
func pairClosedForGamma(tx *gorm.DB, a, b, selfID uuid.UUID, linkType string) (bool, error) {
	var linkCount int64
	if err := tx.Model(&LinkModel{}).
		Where("deleted_at IS NULL").
		Where("id <> ?", selfID).
		Where("(source_note_id = ? AND target_note_id = ?) OR (source_note_id = ? AND target_note_id = ?)",
			a, b, b, a).
		Count(&linkCount).Error; err != nil {
		return false, err
	}
	if linkCount > 0 {
		return true, nil
	}

	noteA, noteB := link.NormalizePair(a, b)
	var rejectionCount int64
	if err := tx.Model(&LinkSuppressionModel{}).
		Where("note_a_id = ? AND note_b_id = ?", noteA, noteB).
		Where("link_type IS NULL OR link_type = ?", linkType).
		Count(&rejectionCount).Error; err != nil {
		return false, err
	}
	return rejectionCount > 0, nil
}
