# Guía de trabajo del backend

## Stack y arquitectura

- Backend escrito en Go, con Echo, pgx y PostgreSQL.
- Mantener la separación por capas:
  - `internal/handlers`: transporte HTTP, autorización y mapeo de errores.
  - `internal/services`: reglas de negocio y coordinación.
  - `internal/repository`: persistencia y consultas SQL.
  - `internal/models`: entidades y contratos internos.
  - `migrations`: evolución versionada del esquema PostgreSQL.
- El sistema es un SaaS multiempresa. Toda lectura, escritura y unión debe conservar el aislamiento por `company_id`.
- Obtener `company_id` del contexto autenticado. Nunca aceptarlo desde parámetros, JSON u otros datos controlados por el cliente.
- No modificar autenticación ni aislamiento multiempresa sin una tarea específica.

## Planificación semanal

- El flujo de estados es `draft → invalid → validated → published`.
- Una malla inválida nunca puede publicarse.
- Modificar una malla validada invalida su validación y obliga a revalidarla.
- Las mallas publicadas son inmutables.
- Los horarios publicados se conservan mediante snapshots de las asignaciones semanales.
- La malla publicada es la fuente oficial de planificación para asistencia y Dashboard.
- No volver a usar `user_shifts`, patrones ni valores empresariales predeterminados como fuente de planificación.
- Calcular horas, límites y duraciones internamente en minutos.
- Tratar las fechas de planificación como fechas civiles (`YYYY-MM-DD`), sin conversiones implícitas de zona horaria.

## API, errores y migraciones

- Todos los mensajes potencialmente visibles deben estar en español.
- No exponer errores internos, consultas SQL, credenciales ni información de otros tenants.
- Toda migración debe incluir sus archivos `up` y `down` correspondientes.
- No agregar fallbacks legacy silenciosos cuando falte planificación publicada.

## Verificación

Antes de entregar, ejecutar:

```text
gofmt -w <archivos-go-modificados>
go test ./...
gofmt -d <archivos-go-modificados>
git diff --check
```

En este entorno, donde Go no está instalado localmente, usar Docker desde la raíz del repositorio:

```powershell
docker run --rm -v "${PWD}:/app" -w /app golang:1.23-alpine gofmt -w <archivos-go-modificados>
docker run --rm -v "${PWD}:/app" -w /app golang:1.23-alpine go test ./...
docker run --rm -v "${PWD}:/app" -w /app golang:1.23-alpine gofmt -d <archivos-go-modificados>
git diff --check
```

## Aprendizajes que deben preservarse

- Validar explícitamente las mallas vacías; no asumir que una malla sin asignaciones es válida.
- Bloquear la publicación antes de mutar datos si la versión validada, el estado o los límites no son válidos.
- Mantener compatibilidad con el formato vigente de `work_shifts.days`/`shift.days`; normalizar nombres de días sin cambiar silenciosamente su contrato.
- Construir snapshots completos al asignar y resolver siempre desde ellos, sin releer la plantilla para alterar una publicación histórica.
- Usar control de versión para detectar conflictos y evitar que una edición concurrente sobrescriba cambios o publique una versión obsoleta.

## Limitaciones legacy pendientes

- Existen tablas, repositorios, funciones o triggers legacy relacionados con `user_shifts`, patrones y resúmenes precalculados. Su presencia no autoriza a utilizarlos como planificación oficial.
- Puede haber consultas antiguas que todavía no reciban `company_id` o que dependan de la zona de sesión SQL. Deben tratarse como deuda pendiente hasta una tarea específica de migración.
- Los nombres de algunos campos de compatibilidad pueden conservar semántica histórica ambigua. No asumir que ya fueron retirados o corregidos.
- No eliminar tablas, triggers, funciones ni compatibilidad legacy sin una tarea y migración explícitas.
