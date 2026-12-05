#!/usr/bin/env bash
# Cold raw snapshot of the personal stack volumes (BACKUP-5) — Linux/Mac twin
# of backup-personal-volumes-raw.ps1. Archives the volumes directly with tar;
# needs NO running containers. Naming matches guard-personal-data.py:
#   personal-volumes-raw-<yyyy-MM-dd-HHmmss>-<volume-suffix>.tar.gz
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
KG_DIR="${KG_BACKUP_DIR:-}"
if [ -z "$KG_DIR" ] && [ -f "$SCRIPT_DIR/backup-policy.env" ]; then
  KG_DIR=$(grep -E '^\s*KG_BACKUP_DIR\s*=' "$SCRIPT_DIR/backup-policy.env" | head -1 | cut -d= -f2- | tr -d '[:space:]')
fi
if [ -z "$KG_DIR" ]; then echo "  [ERROR] KG_BACKUP_DIR not set" >&2; exit 1; fi
case "$KG_DIR" in /*) dest="$KG_DIR" ;; ~*) dest="${KG_DIR/#\~/$HOME}" ;; *) dest="$HOME/$KG_DIR" ;; esac

project="${COMPOSE_PROJECT_NAME:-knowledge-graph}"
helper="nginx:alpine"
docker image inspect "$helper" >/dev/null 2>&1 || helper="alpine"

ts=$(date +%Y-%m-%d-%H%M%S)
made_pg=0; made_mongo=0
for v in pgdata_personal mongodbdata_personal redisdata_personal; do
  vol="${project}_${v}"
  docker volume inspect "$vol" >/dev/null 2>&1 || { echo "  [WARN] volume $vol not found — skipped" >&2; continue; }
  out="personal-volumes-raw-${ts}-${v}.tar.gz"
  docker run --rm -v "${vol}:/data" -v "${dest}:/backup" "$helper" tar czf "/backup/${out}" -C /data .
  if [ -s "${dest}/${out}" ]; then
    echo "  ${out} ($(du -k "${dest}/${out}" | cut -f1) KB)"
    [ "$v" = pgdata_personal ] && made_pg=1
    [ "$v" = mongodbdata_personal ] && made_mongo=1
  else
    echo "  [ERROR] ${out} not created or empty" >&2; exit 1
  fi
done
[ "$made_pg" = 1 ] && [ "$made_mongo" = 1 ] || { echo "  [ERROR] pgdata/mongodbdata snapshot missing" >&2; exit 1; }
echo "Raw volume snapshot done"
