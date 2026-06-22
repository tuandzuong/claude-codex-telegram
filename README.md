# claude-codex-telegram

Telegram bot để điều khiển VPS qua AI — hỗ trợ cả **Claude Code** (Anthropic) và **OpenAI Codex**. Gửi tin nhắn tự nhiên, bot sẽ đọc file, sửa code, chạy lệnh trên server của bạn.

## Tính năng

- **Hai provider AI:** chuyển đổi giữa Claude Code và OpenAI Codex bằng một lệnh
- **Streaming real-time:** phản hồi hiển thị ngay khi AI đang xử lý
- **Multi-model:** Sonnet / Opus / Haiku cho Claude; GPT-5 / Default cho Codex
- **Session liên tục:** AI nhớ ngữ cảnh giữa các tin nhắn trong cùng session
- **Hai chế độ:** Agent (đọc/sửa/chạy) và Plan (chỉ đọc, lập kế hoạch)
- **Đa thư mục:** chuyển project bằng `/cd`
- **Lịch tự động:** đặt lịch nhắc/chạy hằng ngày theo giờ
- **Bảo mật:** chỉ cho phép Telegram User ID được cấu hình

## Yêu cầu

- **Go** 1.22+
- **PM2** — `npm install -g pm2`
- **Claude Code CLI** — [hướng dẫn cài](https://docs.anthropic.com/claude-code)
- **OpenAI Codex CLI** — [hướng dẫn cài](https://github.com/openai/codex)

## Cài đặt

### 1. Clone và cấu hình

```bash
git clone https://github.com/your-username/claude-codex-telegram.git
cd claude-codex-telegram
cp .env.example .env
nano .env
```

### 2. Lấy Telegram Bot Token

1. Nhắn tin với [@BotFather](https://t.me/botfather) → `/newbot`
2. Copy token vào `TELEGRAM_BOT_TOKEN`

### 3. Lấy Telegram User ID

Nhắn tin với [@userinfobot](https://t.me/userinfobot), copy ID vào `ALLOWED_USER_IDS`.

### 4. Đăng nhập CLI (1 lần duy nhất)

```bash
# Claude Code
claude /login

# Codex (nếu chưa có config)
codex auth login
```

### 5. Deploy

```bash
bash deploy.sh
```

Xem log: `pm2 logs claude-codex-telegram`

## Biến môi trường

Xem [.env.example](.env.example) để biết đầy đủ. Các biến quan trọng:

| Biến | Bắt buộc | Mô tả |
|------|----------|-------|
| `TELEGRAM_BOT_TOKEN` | ✅ | Token từ @BotFather |
| `ALLOWED_USER_IDS` | ✅ | Danh sách User ID được phép (cách nhau dấu phẩy) |
| `ANTHROPIC_API_KEY` | ✅* | API key Anthropic (cần cho Claude) |
| `OPENAI_API_KEY` | ✅* | API key OpenAI (cần cho Codex) |
| `DEFAULT_WORK_DIR` | | Thư mục mặc định (mặc định: `/www/wwwroot`) |
| `CODEX_PATH` | | Đường dẫn binary codex nếu không có trong PATH |
| `DEBUG` | | `true` để in raw JSON stream ra log |

## Lệnh Telegram

### Provider & Model
| Lệnh | Mô tả |
|------|-------|
| `/provider claude` | Chuyển sang Claude Code |
| `/provider codex` | Chuyển sang OpenAI Codex |
| `/model` | Chọn model qua inline keyboard |

### Chế độ
| Lệnh | Mô tả |
|------|-------|
| `/agent` | Chế độ Agent: đọc/sửa file, chạy lệnh (mặc định) |
| `/plan` | Chế độ Plan: chỉ đọc, không thực thi |

### Điều hướng
| Lệnh | Mô tả |
|------|-------|
| `/pwd` | Xem thư mục đang làm việc |
| `/cd tên-project` | Chuyển sang `/www/wwwroot/tên-project` |
| `/cd /đường/dẫn` | Chuyển sang thư mục bất kỳ |
| `/status` | Xem provider, model, chế độ và thư mục hiện tại |
| `/reset` | Bắt đầu session mới (xóa ngữ cảnh) |

### Lịch tự động
| Lệnh | Mô tả |
|------|-------|
| `/chat 5:00 Tin nhắn` | Đặt lịch gửi mỗi ngày lúc 5:00 |
| `/chat list` | Xem danh sách lịch |
| `/chat del 1` | Xóa lịch số 1 |

## Ví dụ sử dụng

```
sửa lỗi trong file index.php
tạo API endpoint đăng nhập với JWT
kiểm tra error log PHP hôm nay
tối ưu query SQL trong UserModel.php
```

## Cấu trúc dự án

```
claude-codex-telegram/
├── main.go          # Toàn bộ logic bot
├── deploy.sh        # Script build và khởi động PM2
├── go.mod / go.sum
├── .env             # Config thực tế (không commit)
├── .env.example     # Mẫu cấu hình
├── data/
│   ├── sessions.db  # SQLite lưu session (tự tạo)
│   └── state.json   # Thư mục làm việc cuối
└── .claude/
    └── settings.local.json
```

## Xem log

```bash
pm2 logs claude-codex-telegram

# Debug mode
DEBUG=true pm2 restart claude-codex-telegram --update-env
```

## .gitignore gợi ý

```
.env
data/
claude-bot
```

## License

MIT
# claude-codex-telegram
