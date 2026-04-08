# Deployment Guide

## Live URLs

| Service | URL |
|---------|-----|
| Frontend | https://decamint-ticfe-irsovh-c5ce33-98-70-43-196.traefik.me/ |
| Backend | https://decamint-ticbe-5r88tk-d69fe9-98-70-43-196.traefik.me/ |
| Backend Healthcheck | https://decamint-ticbe-5r88tk-d69fe9-98-70-43-196.traefik.me/healthcheck |

---

## Infrastructure

| Layer | Technology |
|-------|------------|
| Cloud VM | Azure Virtual Machine |
| Deployment & CI/CD | [Dokploy](https://dokploy.com) |
| Reverse Proxy | Traefik (built into Dokploy) |
| SSL | Let's Encrypt (auto-provisioned by Traefik) |
| Database | Neon (managed PostgreSQL, external) |

Dokploy runs on the Azure VM and manages containers, domains, SSL certificates, and deploys automatically on every `git push`.

---

## How It Works

```
User Browser
    │
    │  HTTPS (443)
    ▼
Azure VM
    │
    ▼
Traefik (reverse proxy — built into Dokploy)
    │                         │
    ▼                         ▼
Frontend Container        Backend Container
nginx:80                  nakama:7350
(React + Vite)            (Go plugin)
                               │
                               ▼
                          Neon PostgreSQL
                          (external, cloud)
```

All public traffic enters on port **443** only. Traefik routes to the correct container based on the subdomain. Ports 7349/7350/7351 are internal — not exposed publicly on the Azure NSG.

---

## First-Time Setup on a New Azure VM

### 1. Azure NSG — Required Inbound Rules

In **Azure Portal → VM → Networking → Inbound port rules**, ensure these ports are open:

| Port | Protocol | Purpose |
|------|----------|---------|
| 22 | TCP | SSH access |
| 80 | TCP | HTTP (Traefik redirects to HTTPS) |
| 443 | TCP | HTTPS (all app traffic) |
| 3000 | TCP | Dokploy dashboard |

Do **not** open 7349, 7350, or 7351 — these are internal container ports.

### 2. Install Dokploy on the VM

SSH into the VM and run:

```bash
curl -sSL https://dokploy.com/install.sh | sh
```

Then open `http://<VM_PUBLIC_IP>:3000` in your browser to access the Dokploy dashboard and complete setup.

---

## Deploying the Backend

### In Dokploy — Create a new Application

1. **New Project** → give it a name (e.g. `tic-tac-toe`)
2. **New Service → Application**
3. Connect your Git repository (GitHub)
4. Set build configuration:
   - **Build Type:** `Dockerfile`
   - **Dockerfile path:** `Dockerfile`
5. Add environment variable:
   ```
   DB_ADDRESS=<your Neon connection string>
   ```
6. **Domains** → Add domain:
   - Container Port: `7350`
   - HTTPS: on
   - Certificate: Let's Encrypt

### Backend Dockerfile (already in repo)

```dockerfile
# Stage 1: Build the Go plugin
FROM heroiclabs/nakama-pluginbuilder:latest AS builder
WORKDIR /backend
COPY . .
RUN go build --trimpath -buildmode=plugin -o ./build/nakama-plugin.so .

# Stage 2: Run Nakama
FROM heroiclabs/nakama:latest
COPY --from=builder /backend/build/nakama-plugin.so /nakama/data/modules/nakama-plugin.so
EXPOSE 7349 7350 7351
ENTRYPOINT ["/bin/sh", "-ecx", \
  "/nakama/nakama migrate up --database.address ${DB_ADDRESS} && \
   exec /nakama/nakama \
     --name nakama1 \
     --database.address ${DB_ADDRESS} \
     --logger.level DEBUG \
     --session.token_expiry_sec 7200 \
     --runtime.path /nakama/data/modules"]
```

---

## Deploying the Frontend

### In Dokploy — Create another Application

1. **New Service → Application** (inside the same project)
2. Connect the frontend Git repository
3. Set build configuration:
   - **Build Type:** `Dockerfile`
   - **Dockerfile path:** `Dockerfile`
4. Add build arguments (or set as environment variables):
   ```
   VITE_NAKAMA_HOST=decamint-ticbe-5r88tk-d69fe9-98-70-43-196.traefik.me
   VITE_NAKAMA_PORT=443
   VITE_NAKAMA_USE_SSL=true
   ```
5. **Domains** → Add domain:
   - Container Port: `80`
   - HTTPS: on
   - Certificate: Let's Encrypt

### Frontend Dockerfile (in frontend repo)

Multi-stage build: Node builds the Vite app → nginx serves the static files.

```dockerfile
FROM node:22-alpine AS builder
WORKDIR /app
ARG VITE_NAKAMA_HOST
ARG VITE_NAKAMA_PORT=443
ARG VITE_NAKAMA_USE_SSL=true
ENV VITE_NAKAMA_HOST=$VITE_NAKAMA_HOST
ENV VITE_NAKAMA_PORT=$VITE_NAKAMA_PORT
ENV VITE_NAKAMA_USE_SSL=$VITE_NAKAMA_USE_SSL
COPY package*.json ./
RUN npm ci
COPY . .
RUN npm run build

FROM nginx:stable-alpine
COPY --from=builder /app/dist /usr/share/nginx/html
# SPA fallback
RUN printf 'server {\n  listen 80;\n  root /usr/share/nginx/html;\n  index index.html;\n  location / { try_files $uri $uri/ /index.html; }\n}\n' \
    > /etc/nginx/conf.d/default.conf
EXPOSE 80
CMD ["nginx", "-g", "daemon off;"]
```

---

## CI/CD — Auto Deploy on Git Push

Dokploy supports automatic deployments via GitHub webhooks.

### Setup

1. In Dokploy, open the service → **General** tab → copy the **Webhook URL**
2. In GitHub → repository → **Settings → Webhooks → Add webhook**:
   - Payload URL: paste the Dokploy webhook URL
   - Content type: `application/json`
   - Event: **Just the push event**
3. Click **Add webhook**

From this point on, every `git push` to the connected branch triggers an automatic rebuild and redeploy with zero downtime.

---

## First-Time Browser Setup (SSL Warning)

The backend domain uses a self-signed or Traefik-issued certificate that some browsers flag on first visit.

1. Go to the backend URL directly:
   ```
   https://decamint-ticbe-5r88tk-d69fe9-98-70-43-196.traefik.me/healthcheck
   ```
2. Browser shows a security warning — click **Advanced** → **Proceed to site**
3. You should see: `{}`
4. The browser has now trusted the certificate for this session
5. Go to the frontend and use the app normally — WebSocket connections will work

> This only needs to be done once per browser. It happens because the `.traefik.me` subdomain certificates are issued dynamically by Traefik.

---

## Testing the Deployed App

### 1. Backend health
```
https://decamint-ticbe-5r88tk-d69fe9-98-70-43-196.traefik.me/healthcheck
```
Expected: `{}`

### 2. Full multiplayer test

1. Open the frontend in two browser windows (normal + incognito)
2. **Sign up** with two different email accounts (accounts are created automatically on first login)
3. Click **Find Match** in both windows
4. Nakama pairs the two players automatically — both boards appear
5. Play the game to completion
6. Check that the result, score, and leaderboard update correctly

See [TESTING.md](TESTING.md) for the full end-to-end test checklist.

---

## Redeploying Manually

If you need to force a redeploy without a git push:

1. Open Dokploy dashboard → select the service
2. Click **Deploy** (top right)
3. Watch the build log in the **Logs** tab

---

## Environment Variables Reference

### Backend

| Variable | Description | Example |
|----------|-------------|---------|
| `DB_ADDRESS` | Neon PostgreSQL connection string | `user:pass@host:5432/db?sslmode=require` |

### Frontend (build-time `VITE_*`)

| Variable | Description | Value in prod |
|----------|-------------|---------------|
| `VITE_NAKAMA_HOST` | Backend hostname (no protocol) | `decamint-ticbe-5r88tk-d69fe9-98-70-43-196.traefik.me` |
| `VITE_NAKAMA_PORT` | Backend port | `443` |
| `VITE_NAKAMA_USE_SSL` | Enable HTTPS/WSS | `true` |

> `VITE_*` variables are baked into the JS bundle at build time. Never put secrets in them.