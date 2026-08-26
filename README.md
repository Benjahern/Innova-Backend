# TurnoLegal Backend

API REST multiempresa para el sistema de control de asistencia **TurnoLegal**.

## Stack

- **Go 1.23**
- **Echo v4** — framework HTTP
- **pgx v5** — driver nativo de PostgreSQL
- **golang-migrate** — versionado de esquema
- **golang-jwt v5** — autenticación (access + refresh tokens)
- **PostgreSQL 16** — persistencia

## Arquitectura en capas

```
cmd/api/              Entry point + wiring de rutas
internal/
  config/             Carga de configuración desde variables de entorno
  db/                 Conexión pgx y pool
  handlers/           Capa HTTP (Echo): parseo, auth, mapeo de errores
  middleware/         JWT y guards (super-admin, company-scoping)
  repository/         Acceso a datos: queries SQL con pgx
  services/           Reglas de negocio y orquestación
  models/             Entidades y DTOs internos
migrations/           Evolución versionada del esquema PostgreSQL
deploy/               Compose, backup/restore y proxy opcional (Caddy)
```

Toda la lógica de negocio vive en `services/`. Los `handlers/` solo traducen HTTP ↔ servicios. Los `repository/` son la única capa que toca SQL.

## Características de dominio

- **SaaS multiempresa.** Todo acceso a datos pasa por `company_id` que se obtiene del contexto autenticado. Nunca se acepta `company_id` del cliente.
- **Malla semanal oficial.** Flujo `draft → invalid → validated → published`. Las mallas publicadas son inmutables; cualquier mutación sobre una validada la invalida y obliga a revalidar.
- **Snapshots de publicación.** Al publicar, se congela un snapshot completo de asignaciones; la asistencia y el dashboard leen del snapshot, no de la plantilla.
- **Horas y duraciones en minutos** internamente. Fechas en formato civil `YYYY-MM-DD`, sin conversiones implícitas de zona horaria.
- **Concurrencia.** Las mutaciones de mallas requieren `expected_version` y devuelven `409` ante conflictos.
- **Auth.** JWT access (15 m por defecto) + refresh (168 h). Cookies para sesión SSR en el frontend.

## Variables de entorno

Copia `.env.example` a `.env` y completa los valores:

| Variable | Descripción |
|---|---|
| `POSTGRES_USER`, `POSTGRES_PASSWORD`, `POSTGRES_DB` | Credenciales de la base de datos |
| `POSTGRES_VERSION` | Tag de imagen de Postgres (default `16`) |
| `POSTGRES_SSLMODE` | `disable` para red Docker privada, `require` para Postgres externo |
| `SERVER_HOST`, `SERVER_PORT` | Bind del API (default `0.0.0.0:8080`) |
| `JWT_SECRET` | **Obligatorio.** Valor largo y aleatorio. Sin default — el proceso se niega a arrancar. |
| `JWT_ACCESS_EXPIRY` | Vida del access token (default `15m`) |
| `JWT_REFRESH_EXPIRATION` | Vida del refresh token (default `168h`) |
| `INITIAL_ADMIN_PASSWORD` | **Obligatorio solo en el primer arranque.** Crea `admin@turno.cl` con ese password. El proceso falla si la tabla `admin_users` está vacía y esta variable falta. Se ignora en arranques posteriores. |

`DATABASE_URL` se compone en el compose: `postgresql://${POSTGRES_USER}:${POSTGRES_PASSWORD}@postgres:5432/${POSTGRES_DB}?sslmode=...`.

## Endpoints

Base: `/api/v1`.

### Públicos (sin JWT)

```
POST   /api/v1/auth/register
POST   /api/v1/auth/login
POST   /api/v1/auth/refresh
POST   /api/v1/admin/login             # login del super-admin
GET    /api/v1/public/companies/:name/config
GET    /api/v1/public/logos/:filename
GET    /health
```

`/api/v1/auth/*` tiene rate-limit (10 rps, burst 20) por IP real.

### Protegidos (JWT de usuario)

```
POST   /api/v1/auth/logout

# Asistencia
POST   /api/v1/attendance
GET    /api/v1/attendance/me
GET    /api/v1/attendance
GET    /api/v1/attendance/audit
GET    /api/v1/attendance/export
GET    /api/v1/attendance/export/:userId

# Trabajadores
GET    /api/v1/users
POST   /api/v1/users
GET    /api/v1/users/:id
PUT    /api/v1/users/:id
DELETE /api/v1/users/:id
POST   /api/v1/users/:id/shifts
POST   /api/v1/users/:id/token

# Dashboard
GET    /api/v1/dashboard

# Turnos y patrones
GET    /api/v1/shifts
POST   /api/v1/shifts
GET    /api/v1/shifts/:id
PUT    /api/v1/shifts/:id
DELETE /api/v1/shifts/:id
GET    /api/v1/patterns
POST   /api/v1/patterns
PUT    /api/v1/patterns/:id
DELETE /api/v1/patterns/:id

# Sucursales
GET    /api/v1/branches
POST   /api/v1/branches
DELETE /api/v1/branches/:id

# Empresa
GET    /api/v1/company
PUT    /api/v1/company
POST   /api/v1/company/logo

# Mallas semanales
POST   /api/v1/weekly-schedules
GET    /api/v1/weekly-schedules
GET    /api/v1/weekly-schedules/:id
POST   /api/v1/weekly-schedules/:id/assignments
PUT    /api/v1/weekly-schedules/:id/assignments/:assignmentId
DELETE /api/v1/weekly-schedules/:id/assignments/:assignmentId
POST   /api/v1/weekly-schedules/:id/validate
POST   /api/v1/weekly-schedules/:id/publish
```

### Super-admin (JWT + guard `rol = super_admin`)

```
GET    /api/v1/admin/companies
POST   /api/v1/admin/companies
PUT    /api/v1/admin/companies/:id
DELETE /api/v1/admin/companies/:id
POST   /api/v1/admin/companies/:id/logo
```

## Migraciones

Versionadas con `golang-migrate`. Archivos `NNN_*.up.sql` y `NNN_*.down.sql`. Se ejecutan automáticamente al arrancar el binario, en orden ascendente. No agregar fallbacks legacy silenciosos cuando falte planificación publicada.

Estado actual:

```
001_tables                         # esquema base
002_weekly_schedules               # mallas semanales
003_planning_attendance_context    # snapshots + contexto asistencia↔planificación
```

## Desarrollo local

### Con Docker (recomendado)

```bash
cd deploy
cp .env.example .env
docker compose up -d --build
docker compose logs -f backend
```

La red Docker `innova` debe existir antes de levantar:

```bash
docker network create innova
```

El frontend (`innova-Frontend/deploy`) usa la misma red para resolver `backend` por nombre.

### Sin Docker (requiere Go 1.23 y Postgres local)

```bash
export DATABASE_URL="postgresql://postgres:postgres@localhost:5432/turno_papa?sslmode=disable"
export JWT_SECRET="dev-secret-change-me"
export JWT_ACCESS_EXPIRY="15m"
export JWT_REFRESH_EXPIRATION="168h"
export INITIAL_ADMIN_PASSWORD="change-me"
export SERVER_HOST="0.0.0.0"
export SERVER_PORT="8080"

go mod download
go run ./cmd/api
```

### Verificación

```bash
gofmt -w <archivos-go-modificados>
go test ./...
gofmt -d <archivos-go-modificados>
git diff --check
```

Sin Go instalado localmente, vía Docker:

```bash
docker run --rm -v "${PWD}:/app" -w /app golang:1.23-alpine gofmt -w <archivos-go-modificados>
docker run --rm -v "${PWD}:/app" -w /app golang:1.23-alpine go test ./...
docker run --rm -v "${PWD}:/app" -w /app golang:1.23-alpine gofmt -d <archivos-go-modificados>
```

## Despliegue en producción

Build multi-stage definido en `Dockerfile` (alpine + CGO deshabilitado). Imagen final expone `8080`.

En Coolify / Traefik / Cloudflare Tunnel:

- Apuntar el ingress a `http://backend:8080`.
- **No** publicar Postgres al exterior. Para debug, usar túnel SSH.
- El backend espera `JWT_SECRET` e `INITIAL_ADMIN_PASSWORD` (solo primer arranque) configurados.
- Subir backups vía `deploy/backup.sh` (cron externo recomendado).

## Mensajes e idioma

Todos los mensajes visibles para el cliente deben estar en español. No exponer mensajes internos de pgx, errores de SQL ni detalles de otros tenants.

## Limitaciones legacy

Existen tablas, repositorios y triggers relacionados con `user_shifts`, patrones y resúmenes precalculados. **Su presencia no los autoriza como fuente de planificación oficial.** Cualquier consulta que no reciba `company_id` o dependa de la zona de sesión SQL es deuda pendiente hasta una tarea de migración explícita.
