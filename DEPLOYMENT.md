# Deploy en servidor propio (sin PaaS)

Guía para levantar los 3 servicios (Postgres, backend, frontend) en un servidor propio
con Docker. Cubre los dos repos: este (`Innova-Backend`) y `innova-Frontend`.

## 1. Requisitos

- Un servidor Linux (VPS, bare metal, lo que sea) con:
  - **Docker Engine** 24+ y el plugin **Docker Compose v2** (`docker compose version`
    debe funcionar; si solo tienes `docker-compose` con guion, es la v1 y estos archivos
    no la usan).
  - Puertos `8080` (backend) y `3000` (frontend) libres, o cambia `SERVER_PORT`/`NUXT_PORT`
    en los `.env` de abajo.
- **No hace falta instalar Postgres aparte**: el `docker-compose.yml` del backend levanta
  su propio contenedor `postgres:16` (versión fijada, configurable con `POSTGRES_VERSION`
  si necesitas otra).
- Clonar ambos repos en el servidor (no importa en qué carpeta, ni si son hermanos — cada
  uno se construye desde su propio contexto):
  ```bash
  git clone <url-de-Innova-Backend>
  git clone <url-de-innova-Frontend>
  ```

## 2. Orden de arranque

Los tres servicios van en este orden — **postgres y backend primero, frontend después**,
porque el frontend necesita que el backend ya esté respondiendo:

### Paso 0 — red compartida (una sola vez)

Backend y frontend son dos `docker compose` independientes (uno por repo). Para que el
frontend pueda llamar al backend por nombre de servicio en vez de una IP, comparten una
red Docker externa que se crea a mano, una vez:

```bash
docker network create innova
```

### Paso 1 — Postgres + backend

```bash
cd Innova-Backend
cp .env.example .env
# edita .env con tus valores (ver sección 3 más abajo)
cd deploy
docker compose --env-file ../.env up --build -d
```

`depends_on` + healthcheck ya hacen que el backend espere a que Postgres esté listo antes
de arrancar — no hace falta orquestar eso a mano. El backend corre sus propias migraciones
al iniciar (`migrate.Up()` en `main.go`) y siembra el super-admin inicial si la tabla
`admin_users` está vacía (usando `INITIAL_ADMIN_PASSWORD`, ver abajo).

Confirma que subió bien antes de seguir:
```bash
docker compose --env-file ../.env logs backend --tail=50
# busca: "Migrations applied successfully" y "Seeded initial super-admin"
curl http://localhost:8080/health
```

### Paso 2 — frontend

```bash
cd ../../innova-Frontend
cp .env.example .env
# edita .env con tus valores (ver sección 3 más abajo)
cd deploy
docker compose --env-file ../.env up --build -d
```

Esto levanta el servicio `frontend` (build de producción, sin hot-reload ni código fuente
montado). **No uses el perfil `dev`** en un servidor real — `frontend-dev` es solo para
desarrollo local:
```bash
# NO en el servidor de producción, solo en tu máquina de desarrollo:
docker compose --env-file ../.env --profile dev up --build frontend-dev
```

## 3. Variables de entorno — lista completa

Ninguna trae un valor real; son placeholders. Cópialas a tu `.env` y complétalas tú.

### `Innova-Backend/.env`

| Variable | Descripción | Obligatoria |
|---|---|---|
| `POSTGRES_USER` | Usuario de Postgres. Cualquier nombre, ej. `innova_prod`. | Sí |
| `POSTGRES_PASSWORD` | Contraseña de ese usuario. Genera una fuerte (`openssl rand -base64 24`), no reutilices nada de este repo. | Sí |
| `POSTGRES_DB` | Nombre de la base de datos, ej. `innova_prod`. | Sí |
| `POSTGRES_VERSION` | Tag de la imagen `postgres:X`. | No (default `16`) |
| `POSTGRES_SSLMODE` | `sslmode` de la conexión backend→postgres. Dejar `disable` si ambos corren en la misma red Docker de este servidor (el caso normal acá); cambiar a `require` solo si apuntas a un Postgres externo a esta red. | No (default `disable`) |
| `SERVER_HOST` | Interfaz en la que escucha el backend dentro del contenedor. | No (default `0.0.0.0`, no lo toques salvo que sepas por qué) |
| `SERVER_PORT` | Puerto del backend, tanto dentro del contenedor como el mapeado al host. | No (default `8080`) |
| `JWT_SECRET` | Secreto para firmar los JWT de sesión. **Genera uno propio y aleatorio** (`openssl rand -hex 32`). El backend ahora rechaza arrancar si esto queda vacío. | **Sí, sin default** |
| `JWT_ACCESS_EXPIRY` | Duración del access token, formato Go (`15m`, `1h`). | No (default `15m`) |
| `JWT_REFRESH_EXPIRATION` | Duración del refresh token. | No (default `168h`) |
| `INITIAL_ADMIN_PASSWORD` | Contraseña del super-admin inicial (`admin@turno.cl`), **solo se usa la primera vez** que la tabla `admin_users` está vacía; en arranques siguientes se ignora aunque quede seteada. Elige una que TÚ vayas a usar para el login de verificación del punto 4. | **Sí en el primer arranque** |
| `DOMAIN` | Solo si usas `deploy/docker-compose.proxy.yml` (sección 5, HTTPS). Tu dominio real, con un registro DNS A apuntando a este servidor. No va en `.env` — se pasa inline al comando (`DOMAIN=tu-dominio.cl docker compose ...`). | Solo si usas HTTPS con Caddy |

Postgres **no publica ningún puerto al host**: solo es alcanzable desde dentro de la red
Docker `innova`, es decir, desde el propio contenedor `backend`. No hay `POSTGRES_PORT`
que setear porque no hay nada que mapear.

Para debug manual, la opción más simple es entrar directo a `psql` dentro del contenedor,
sin exponer ni tunelizar nada:
```bash
ssh usuario@TU_SERVIDOR
docker compose --env-file ../.env exec postgres psql -U <POSTGRES_USER> -d <POSTGRES_DB>
```

Si necesitas apuntar un cliente gráfico (DBeaver, TablePlus, etc.) desde tu máquina en vez
de la terminal del servidor, abre un túnel SSH directo a la IP del contenedor
`innova-postgres` dentro de la red `innova` (`docker network inspect innova` te la da) y
ciérralo cuando termines — nunca vuelvas a publicar el puerto en el `docker-compose.yml`:
```bash
ssh -L 5432:<ip-de-innova-postgres-en-la-red-innova>:5432 usuario@TU_SERVIDOR
# en otra terminal, en tu máquina local:
psql -h localhost -U <POSTGRES_USER> -d <POSTGRES_DB>
```
Esto nunca abre el puerto hacia internet — solo existe mientras la sesión SSH está viva,
y solo para quien tenga acceso SSH al servidor.

### `innova-Frontend/.env`

| Variable | Descripción | Obligatoria |
|---|---|---|
| `NODE_ENV` | Modo de Node/Nuxt. | No (default `production` en el servicio `frontend`) |
| `NUXT_HOST` | Interfaz en la que escucha el frontend dentro del contenedor. | No (default `0.0.0.0`) |
| `NUXT_PORT` | Puerto del frontend, dentro del contenedor y mapeado al host. | No (default `3000`) |
| `SERVER_API_BASE` | URL del backend alcanzable **desde dentro del contenedor del frontend** (llamadas server-side/SSR). Si compartes la red `innova` (Paso 0), usa el nombre de servicio: `http://backend:8080/api/v1`. | **Sí, sin default** |
| `API_BASE` | URL del backend alcanzable **desde el navegador del usuario final**. Tiene que ser la IP o el dominio público del servidor — `http://TU_IP_O_DOMINIO:8080/api/v1`. Nunca `localhost`, nunca el nombre de servicio de Docker (el navegador de tu visitante no sabe qué es "backend"). | **Sí, sin default** |
| `BACKEND_URL` | Declarada pero no usada activamente por el código hoy (nada llama a una ruta relativa `/api/...`). Déjala vacía o igual a `API_BASE`. | No |
| `NUXT_PUBLIC_CLARITY_ID` | ID de Microsoft Clarity, si quieres analítica. | No (vacío = deshabilitado) |

`SERVER_API_BASE` y `API_BASE` ahora son obligatorias a nivel de `docker compose`: si
las dejas sin setear, `docker compose up` se niega a arrancar con un mensaje explícito,
en vez de caer en el default `localhost:8080` que trae `nuxt.config.ts` — ese default
funciona en tu laptop de desarrollo, pero en un servidor real el navegador del visitante
intentaría conectarse a **su propia máquina**, no a tu servidor, y todo se vería roto sin
ningún error claro. Por eso estas dos no tienen default en el `docker-compose.yml`.

## 4. Checklist — cómo confirmar que quedó bien

Reemplaza `TU_SERVIDOR` por la IP o el dominio real.

**1. Health check del backend**
```bash
curl http://TU_SERVIDOR:8080/health
# esperado: {"status":"ok","timestamp":"..."}
```

**2. El frontend carga**
```bash
curl -sI http://TU_SERVIDOR:3000/ | head -1
# esperado: HTTP/1.1 200 OK
```
Y ábrelo en el navegador — la pantalla de login debería aparecer sin errores de red en
la consola.

**3. Login de admin, con la contraseña que TÚ elegiste en `INITIAL_ADMIN_PASSWORD`**
```bash
curl -X POST http://TU_SERVIDOR:8080/api/v1/admin/login \
  -H 'Content-Type: application/json' \
  -d '{"email":"admin@turno.cl","password":"<tu INITIAL_ADMIN_PASSWORD>"}'
# esperado: 200 con access_token y refresh_token
```
Si da 401, revisa el log del backend (`docker compose logs backend`) para confirmar que
sembró el admin ("Seeded initial super-admin") y que no había uno previo con otra
contraseña.

**4. Caso de prueba: malla que infringe la Ley 21.561 (límite de horas semanales) y su
bloqueo/corrección**

Este punto crea desde cero una empresa, un trabajador y un turno de prueba, para no
depender de nada creado antes. Todos los valores son de ejemplo — cámbialos si quieres,
no tienen que coincidir con datos reales. Necesitas `curl`, `jq` y `date` de GNU
coreutils (ya vienen en cualquier distro Linux estándar) en la máquina desde la que
corres estos comandos.

*4a. Login como super-admin (el sembrado en el primer arranque, sección 3):*
```bash
HOST=http://TU_SERVIDOR:8080
BASE=$HOST/api/v1

SA=$(curl -s -X POST $HOST/api/v1/admin/login -H 'Content-Type: application/json' \
  -d '{"email":"admin@turno.cl","password":"<tu INITIAL_ADMIN_PASSWORD>"}' | jq -r .access_token)
```

*4b. Crear una empresa de prueba, con su propio admin (el super-admin puede crear
empresas; los endpoints de malla semanal no, por eso el siguiente paso hace login por
separado como el admin de esta empresa):*
```bash
curl -s -X POST $HOST/api/v1/admin/companies -H "Authorization: Bearer $SA" \
  -H 'Content-Type: application/json' -d '{
    "name": "Empresa Demo",
    "default_start_time": "08:00",
    "work_hours_per_week": 42,
    "admin_user": {
      "name": "Admin Empresa Demo",
      "email": "admin@empresa-demo.example",
      "password": "CambiaEstaPassword123"
    },
    "branch": {
      "name": "Casa Matriz",
      "address": "Dirección de ejemplo 123"
    }
  }'
```

*4c. Login como el admin de esa empresa (no el super-admin — los endpoints de abajo
están acotados a la empresa del token):*
```bash
TOK=$(curl -s -X POST $BASE/auth/login -H 'Content-Type: application/json' \
  -d '{"email":"admin@empresa-demo.example","password":"CambiaEstaPassword123"}' \
  | jq -r .access_token)
```

*4d. Crear un trabajador de prueba:*
```bash
WORKER_ID=$(curl -s -X POST $BASE/users -H "Authorization: Bearer $TOK" \
  -H 'Content-Type: application/json' -d '{
    "name": "Trabajador Demo",
    "email": "trabajador@empresa-demo.example",
    "rut": "11111111-1",
    "rol": "worker"
  }' | jq -r .user_id)
```

*4e. Crear un turno de 9 horas efectivas (`08:00–18:00`, colación `13:00–14:00` = 9h;
cinco días de este turno superan el límite semanal de 42h configurado arriba):*
```bash
SID=$(curl -s -X POST $BASE/shifts -H "Authorization: Bearer $TOK" \
  -H 'Content-Type: application/json' -d '{
    "name": "Jornada 9h",
    "start_time": "08:00",
    "end_time": "18:00",
    "lunch_start": "13:00",
    "lunch_end": "14:00",
    "is_active": true
  }' | jq -r .shift_id)
```

Con `$TOK`, `$WORKER_ID` y `$SID` ya listos, sigue con la malla semanal:

```bash
MON=<un lunes cualquiera, formato YYYY-MM-DD>

SCH=$(curl -s -X POST $BASE/weekly-schedules -H "Authorization: Bearer $TOK" \
  -H 'Content-Type: application/json' -d "{\"week_start\":\"$MON\"}")
SCHID=$(echo $SCH | jq -r .schedule_id); VER=$(echo $SCH | jq -r .version)

# asigna el turno de 9h de lunes (i=0) a viernes (i=4): 45h > 42h de límite => infringe
# guarda el assignment_id del viernes (i=4), lo necesita el paso de corrección de abajo
FRIDAY_ASSIGNMENT_ID=""
for i in 0 1 2 3 4; do
  D=$(date -d "$MON +$i day" +%Y-%m-%d)
  RESP=$(curl -s -X POST $BASE/weekly-schedules/$SCHID/assignments -H "Authorization: Bearer $TOK" \
    -H 'Content-Type: application/json' \
    -d "{\"expected_version\":$VER,\"user_id\":\"$WORKER_ID\",\"shift_id\":\"$SID\",\"work_date\":\"$D\"}")
  VER=$((VER+1))
  if [ "$i" -eq 4 ]; then
    FRIDAY_ASSIGNMENT_ID=$(echo $RESP | jq -r .assignment.assignment_id)
  fi
done

# debe mostrar valid:false y una violación de 180 min (3h)
curl -s -X POST $BASE/weekly-schedules/$SCHID/validate -H "Authorization: Bearer $TOK" | jq .

# debe RECHAZAR la publicación (bloqueo real, no solo alerta visual)
curl -s -X POST $BASE/weekly-schedules/$SCHID/publish -H "Authorization: Bearer $TOK" | jq .

# corrige: borra la asignación del viernes
curl -s -X DELETE "$BASE/weekly-schedules/$SCHID/assignments/$FRIDAY_ASSIGNMENT_ID?expected_version=$VER" \
  -H "Authorization: Bearer $TOK"
VER=$((VER+1))

# ahora sí: valid:true, y publish debe funcionar
curl -s -X POST $BASE/weekly-schedules/$SCHID/validate -H "Authorization: Bearer $TOK" | jq .
curl -s -X POST $BASE/weekly-schedules/$SCHID/publish -H "Authorization: Bearer $TOK" | jq .
```

Si los 4 puntos pasan, el deploy quedó funcional de punta a punta.

## 5. HTTPS (opcional, recomendado antes de usar datos reales)

Ninguno de los dos `docker-compose.yml` de arriba termina TLS — todo el tráfico, incluido
el login, va en texto plano hasta acá. `deploy/docker-compose.proxy.yml` agrega un tercer
servicio, Caddy, que obtiene y renueva un certificado de Let's Encrypt automáticamente.

**Requisito**: un dominio real con un registro DNS tipo A apuntando a la IP pública de
este servidor, y los puertos `80`/`443` abiertos hacia afuera.

```bash
cd Innova-Backend/deploy
DOMAIN=tu-dominio.cl docker compose -f docker-compose.proxy.yml up -d
```

Levántalo **después** de que `backend` y `frontend` ya estén corriendo (pasos 1 y 2) —
Caddy los alcanza por nombre de servicio en la red `innova` compartida. La configuración
de rutas vive en `deploy/Caddyfile`: `/health` y `/api/*` van al backend, todo lo demás al
frontend.

Verificación:
```bash
curl https://tu-dominio.cl/health
```

Una vez confirmado que Caddy sirve bien por HTTPS, cambia `API_BASE` en
`innova-Frontend/.env` a `https://tu-dominio.cl/api/v1` (en vez de `http://IP:8080/api/v1`)
y reinicia el frontend, para que el navegador del usuario final también pase por HTTPS.

Como paso adicional de endurecimiento, una vez que confirmes que Caddy funciona, puedes
dejar de publicar `8080`/`3000` directamente al host (cambiar `"${SERVER_PORT}:8080"` por
`"127.0.0.1:${SERVER_PORT}:8080"` en el compose del backend, y análogo en el del
frontend) para que solo sean alcanzables a través de Caddy — el mismo principio que ya
aplicamos a Postgres en la sección 3. No lo dejamos así por defecto en esta guía porque
requiere tener Caddy funcionando primero; sin este paso, HTTPS funciona igual, solo que el
puerto HTTP directo queda disponible en paralelo.

## 6. Backups de Postgres

El volumen `postgres_data` persiste los datos entre reinicios del contenedor, pero **eso
no es un backup** — un volumen corrupto o un `docker volume rm` accidental se lleva todo.

`deploy/backup.sh` hace un `pg_dump` comprimido del contenedor `innova-postgres` (corre
`pg_dump` adentro del contenedor vía `docker exec`, no necesita conectarse desde afuera ni
la contraseña) y borra backups más viejos que el período de retención:

```bash
cd Innova-Backend/deploy
./backup.sh                        # backups/ junto al script, retiene 14 días
./backup.sh /ruta/a/otro/lugar 30  # directorio y retención custom
```

Prográmalo con cron en el servidor (`crontab -e`), por ejemplo todos los días a las 3 AM:
```
0 3 * * * /ruta/completa/a/Innova-Backend/deploy/backup.sh >> /var/log/innova-backup.log 2>&1
```

Guarda los backups fuera de este servidor (rsync a otra máquina, un bucket S3, lo que
tengas) — un backup que vive en el mismo disco que la base de datos no protege contra una
falla de disco.

**Restaurar** un backup con `deploy/restore.sh`:
```bash
./restore.sh backups/innova-turno_papa_dev-20260101-030000.sql.gz
```
Pide confirmación explícita antes de escribir — es destructivo, puede sobrescribir datos
existentes en la base de destino.

Verificado en este entorno: se corrió `backup.sh` contra un Postgres real con el esquema
de las migraciones aplicado, y se restauró ese backup en una base descartable aparte,
confirmando que las 12 tablas quedan íntegras.
