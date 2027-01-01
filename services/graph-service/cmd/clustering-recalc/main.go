// clustering-recalc is the manual P11-4 recalculation command (the spec has
// no on-screen button: «принудительный пересчёт — команда»). It recomputes the
// partition of every visibility scope — or the one given with --scope — and
// invalidates the served layouts of the recalculated scopes so clients
// actually receive the fresh partition instead of the frozen cached one.
//
// Force is the default because repair is the command's reason to exist: the
// memoized result is exactly what a repair run cannot trust. ID inheritance
// still applies inside the recomputation, so the run does not churn the
// stable cluster ids clients already display. --force=false is the cheap
// warm-up mode: inputs whose fingerprint is unchanged reuse the memo.
package main

import (
	"context"
	"flag"
	"log"
	"sort"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"knowledge-graph-graph-service/internal/cache"
	"knowledge-graph-graph-service/internal/clustering"
	"knowledge-graph-graph-service/internal/config"
	"knowledge-graph-graph-service/internal/db"
)

// planScopes resolves which visibility scopes a run covers. An explicit
// --scope wins over enumeration; otherwise every note owner plus the public
// scope, plus the skip-auth test scope when the deployment runs SKIP_AUTH.
func planScopes(ownerIDs []string, includeSkipAuth bool, explicit string) []string {
	if explicit != "" {
		return []string{explicit}
	}
	scopes := append([]string{}, ownerIDs...)
	sort.Strings(scopes)
	scopes = append(scopes, "public")
	if includeSkipAuth {
		scopes = append(scopes, "skip-auth")
	}
	return scopes
}

func main() {
	scope := flag.String("scope", "", "Recalculate only this scope (user id, public, skip-auth)")
	force := flag.Bool("force", true, "Recompute even when the input fingerprint is unchanged (repair mode)")
	timeout := flag.Duration("timeout", 10*time.Minute, "Overall deadline for the whole run")
	flag.Parse()

	log.Println("Clustering recalculation (P11-4)")
	log.Println("================================")

	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("FATAL: failed to load configuration: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()

	pgPool, err := pgxpool.New(ctx, cfg.PostgresURL)
	if err != nil {
		log.Fatalf("database connection failed: %v", err)
	}
	defer pgPool.Close()

	redisClient := redis.NewClient(&redis.Options{Addr: cfg.RedisURL})
	if err := redisClient.Ping(ctx).Err(); err != nil {
		log.Fatalf("redis connection failed: %v", err)
	}
	defer func() {
		if err := redisClient.Close(); err != nil {
			log.Printf("redis close: %v", err)
		}
	}()

	pgClient := db.NewPostgresClient(pgPool, cfg.NLPModelName)
	cacheClient := cache.NewRedisCacheWithConfig(redisClient, cfg)
	svc := clustering.NewService(pgClient, cacheClient, cfg.Clustering, cfg.FullLimit, cfg.ClusteringRecomputeBudget)

	var ownerIDs []string
	if *scope == "" {
		ownerIDs, err = pgClient.GetNoteOwnerIDs(ctx)
		if err != nil {
			log.Fatalf("failed to enumerate note owners: %v", err)
		}
	}
	scopes := planScopes(ownerIDs, cfg.SkipAuth, *scope)
	log.Printf("Scopes to recalculate: %v (force=%v)", scopes, *force)

	failed := 0
	for _, sc := range scopes {
		started := time.Now()
		if *force {
			err = svc.ForceRecalculateScope(ctx, sc)
		} else {
			err = svc.RecalculateScope(ctx, sc)
		}
		if err != nil {
			log.Printf("scope %s: FAILED after %v: %v", sc, time.Since(started), err)
			failed++
			continue
		}

		// The served layout cache is frozen until invalidated; without this
		// the repair would stay invisible until the next unrelated graph event.
		if err := cacheClient.InvalidateScopeLayouts(ctx, sc); err != nil {
			log.Printf("scope %s: recomputed but layout invalidation failed: %v", sc, err)
			failed++
			continue
		}

		state, err := cacheClient.LoadClusteringState(ctx, sc)
		if err != nil || state == nil {
			log.Printf("scope %s: recomputed in %v but state unreadable: %v", sc, time.Since(started), err)
			failed++
			continue
		}
		log.Printf("scope %s: %d clusters, %d subclusters, input %s… in %v",
			sc, len(state.Clusters), len(state.Subclusters), shortHash(state.InputHash), time.Since(started))
	}

	log.Println("================================")
	if failed > 0 {
		log.Fatalf("Done with %d failed scope(s) of %d", failed, len(scopes))
	}
	log.Printf("Done: %d scope(s) recalculated", len(scopes))
}

func shortHash(h string) string {
	if len(h) <= 12 {
		return h
	}
	return h[:12]
}
