# 1. Start local PostgreSQL 17
docker compose up -d

# 2. Download pgx/v5 & bcrypt dependencies and generate go.sum
go mod tidy

# 3. Rebuild static Astro assets
npm --prefix ui run build

# 4. Run the portal (auto-applies 001_init.sql and seeds admin@kintsugi.local)
KINTSUGI_DEV_MODE=true DEV_BYPASS_2FA=true go run ./cmd/server