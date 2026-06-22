#!/bin/bash
set -e

APP_NAME="claude-codex-telegram"
APP_DIR="/www/wwwroot/claude-code-telegram"

# Thêm Go và các tool thường dùng vào PATH
export PATH="/usr/local/go/bin:$HOME/.local/bin:/usr/local/bin:$PATH"

cd "$APP_DIR"

echo "→ Dừng và xóa PM2 cũ..."
pm2 delete "$APP_NAME" 2>/dev/null || true

echo "→ Build..."
go build -o "$APP_NAME" .

echo "→ Khởi động PM2..."
pm2 start "./$APP_NAME" --name "$APP_NAME"
pm2 save

echo "✅ Done. Xem log: pm2 logs $APP_NAME"
