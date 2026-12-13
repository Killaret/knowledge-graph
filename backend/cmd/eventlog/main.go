// Command eventlog is the minimal read access to the VERIFY-LOG-1 durable
// journal. It prints event_log rows as JSON lines, newest first, so reviewers,
// operators and verification harnesses can prove durable events without
// hand-written SQL inside containers.
//
// Examples:
//
//	eventlog --limit 20
//	eventlog --event auth.login.failed --since 1h
//	eventlog --request-id 3f8a... --service worker
//
// The connection string comes from DATABASE_URL (or -dsn). The tool is
// read-only: it never modifies rows.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"knowledge-graph/internal/infrastructure/db"
)

type eventLogRow struct {
	ID         int64          `json:"id"`
	TS         time.Time      `json:"ts"`
	Level      string         `json:"level"`
	Service    string         `json:"service"`
	Event      string         `json:"event"`
	Msg        string         `json:"msg"`
	Layer      string         `json:"layer"`
	RequestID  string         `json:"request_id"`
	Data       map[string]any `json:"data"`
	RecordedAt time.Time      `json:"recorded_at"`
}

func main() {
	dsn := flag.String("dsn", os.Getenv("DATABASE_URL"), "PostgreSQL DSN (defaults to DATABASE_URL)")
	event := flag.String("event", "", "filter by exact event name")
	requestID := flag.String("request-id", "", "filter by request correlation id")
	service := flag.String("service", "", "filter by service (backend, worker, nlp, graph-service)")
	level := flag.String("level", "", "filter by level (debug, info, warn, error)")
	since := flag.Duration("since", 0, "only rows newer than this duration (e.g. 1h, 24h)")
	limit := flag.Int("limit", 50, "maximum rows to print")
	flag.Parse()

	if *dsn == "" {
		log.Fatal("FATAL: no database DSN — set DATABASE_URL or pass -dsn")
	}
	if *limit <= 0 {
		log.Fatal("FATAL: --limit must be positive")
	}

	database, err := db.Connect(*dsn)
	if err != nil {
		log.Fatalf("FATAL: database connection failed: %v", err)
	}

	where := []string{}
	args := []any{}
	if *event != "" {
		where = append(where, "event = ?")
		args = append(args, *event)
	}
	if *requestID != "" {
		where = append(where, "request_id = ?")
		args = append(args, *requestID)
	}
	if *service != "" {
		where = append(where, "service = ?")
		args = append(args, *service)
	}
	if *level != "" {
		where = append(where, "level = ?")
		args = append(args, *level)
	}
	if *since > 0 {
		where = append(where, "ts >= ?")
		args = append(args, time.Now().Add(-*since).UTC())
	}

	query := "SELECT id, ts, level, service, event, msg, layer, request_id, data, created_at FROM event_log"
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY ts DESC, id DESC LIMIT ?"
	args = append(args, *limit)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	rows, err := database.WithContext(ctx).Raw(query, args...).Rows()
	if err != nil {
		log.Fatalf("FATAL: query failed: %v", err)
	}
	defer rows.Close()

	encoder := json.NewEncoder(os.Stdout)
	count := 0
	for rows.Next() {
		var row eventLogRow
		var dataRaw []byte
		if err := rows.Scan(&row.ID, &row.TS, &row.Level, &row.Service, &row.Event, &row.Msg, &row.Layer, &row.RequestID, &dataRaw, &row.RecordedAt); err != nil {
			log.Fatalf("FATAL: scan failed: %v", err)
		}
		row.Data = map[string]any{}
		if len(dataRaw) > 0 {
			if err := json.Unmarshal(dataRaw, &row.Data); err != nil {
				log.Fatalf("FATAL: event_log row %d carries non-object data: %v", row.ID, err)
			}
		}
		if err := encoder.Encode(row); err != nil {
			log.Fatalf("FATAL: encode failed: %v", err)
		}
		count++
	}
	if err := rows.Err(); err != nil {
		log.Fatalf("FATAL: rows iteration failed: %v", err)
	}
	fmt.Fprintf(os.Stderr, "eventlog: %d row(s)\n", count)
}
