#!/usr/bin/env bash
# Backup de Postgres para el stack de Innova. Pensado para correr por cron en
# el servidor (ver DEPLOYMENT.md), no dentro de un contenedor.
#
# Uso: ./backup.sh [directorio_de_backups] [dias_de_retencion]
#   directorio_de_backups  default: ./backups (junto a este script)
#   dias_de_retencion      default: 14
#
# Lee POSTGRES_USER/POSTGRES_DB desde ../.env (mismo archivo que usa
# docker compose). No necesita la contraseña: corre pg_dump DENTRO del
# contenedor de postgres vía "docker exec", no se conecta desde afuera.

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
BACKUP_DIR="${1:-$SCRIPT_DIR/backups}"
RETENTION_DAYS="${2:-14}"
ENV_FILE="$SCRIPT_DIR/../.env"
CONTAINER="innova-postgres"

if [ ! -f "$ENV_FILE" ]; then
  echo "No se encontró $ENV_FILE" >&2
  exit 1
fi

# shellcheck disable=SC1090
POSTGRES_USER=$(grep -E '^POSTGRES_USER=' "$ENV_FILE" | tail -1 | cut -d= -f2-)
POSTGRES_DB=$(grep -E '^POSTGRES_DB=' "$ENV_FILE" | tail -1 | cut -d= -f2-)

if [ -z "$POSTGRES_USER" ] || [ -z "$POSTGRES_DB" ]; then
  echo "No se pudo leer POSTGRES_USER/POSTGRES_DB desde $ENV_FILE" >&2
  exit 1
fi

if ! docker ps --format '{{.Names}}' | grep -qx "$CONTAINER"; then
  echo "El contenedor $CONTAINER no está corriendo — nada que respaldar." >&2
  exit 1
fi

mkdir -p "$BACKUP_DIR"
TIMESTAMP=$(date +%Y%m%d-%H%M%S)
OUT_FILE="$BACKUP_DIR/innova-${POSTGRES_DB}-${TIMESTAMP}.sql.gz"

echo "Respaldando $POSTGRES_DB (usuario $POSTGRES_USER) desde $CONTAINER..."
docker exec "$CONTAINER" pg_dump -U "$POSTGRES_USER" -d "$POSTGRES_DB" | gzip > "$OUT_FILE"

SIZE=$(du -h "$OUT_FILE" | cut -f1)
echo "OK: $OUT_FILE ($SIZE)"

echo "Borrando backups de más de $RETENTION_DAYS días en $BACKUP_DIR..."
find "$BACKUP_DIR" -name 'innova-*.sql.gz' -mtime "+$RETENTION_DAYS" -print -delete
