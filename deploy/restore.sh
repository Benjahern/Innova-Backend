#!/usr/bin/env bash
# Restaura un backup generado por backup.sh. DESTRUCTIVO: reemplaza el
# contenido de la base de datos actual del contenedor innova-postgres.
#
# Uso: ./restore.sh archivo.sql.gz
#
# Antes de correrlo contra un ambiente que te importa, respalda el estado
# actual primero (./backup.sh) — este script no lo hace por ti.

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ENV_FILE="$SCRIPT_DIR/../.env"
CONTAINER="innova-postgres"
FILE="${1:-}"

if [ -z "$FILE" ] || [ ! -f "$FILE" ]; then
  echo "Uso: $0 archivo.sql.gz" >&2
  exit 1
fi
if [ ! -f "$ENV_FILE" ]; then
  echo "No se encontró $ENV_FILE" >&2
  exit 1
fi

POSTGRES_USER=$(grep -E '^POSTGRES_USER=' "$ENV_FILE" | tail -1 | cut -d= -f2-)
POSTGRES_DB=$(grep -E '^POSTGRES_DB=' "$ENV_FILE" | tail -1 | cut -d= -f2-)

if ! docker ps --format '{{.Names}}' | grep -qx "$CONTAINER"; then
  echo "El contenedor $CONTAINER no está corriendo." >&2
  exit 1
fi

echo "Vas a restaurar '$FILE' sobre la base '$POSTGRES_DB' en $CONTAINER."
read -r -p "Esto puede sobrescribir datos existentes. ¿Continuar? [escribe 'si']: " CONFIRM
if [ "$CONFIRM" != "si" ]; then
  echo "Cancelado."
  exit 1
fi

gunzip -c "$FILE" | docker exec -i "$CONTAINER" psql -U "$POSTGRES_USER" -d "$POSTGRES_DB"
echo "Restauración completa."
