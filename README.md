# claude-codex-telegram

**English** | [Tiếng Việt](#tiếng-việt)

A secure Telegram bot for controlling your VPS with AI agents. It lets you run **Claude Code** and **OpenAI Codex** from Telegram, switch providers on demand, stream responses in real time, inspect files, edit code, run shell commands, and schedule recurring automation tasks.

## Features

- **Two AI providers:** switch between Claude Code and OpenAI Codex with one command.
- **Real-time streaming:** see assistant output while the agent is working.
- **Multi-model support:** choose Claude Sonnet / Opus / Haiku or Codex models from Telegram.
- **Persistent sessions:** keep context across messages in the same chat session.
- **Agent and Plan modes:** allow full read/edit/execute workflows, or restrict the assistant to read-only planning.
- **Multi-project navigation:** change the active project directory with `/cd`.
- **Daily scheduled prompts:** run reminders or automation prompts at a fixed time every day.
- **Access control:** only configured Telegram user IDs can use the bot.

## Requirements

- Go 1.22+
- PM2: `npm install -g pm2`
- Claude Code CLI: [installation guide](https://docs.anthropic.com/claude-code)
- OpenAI Codex CLI: [repository](https://github.com/openai/codex)
- A Telegram bot token from [@BotFather](https://t.me/botfather)

## Installation

### 1. Clone the repository

```bash
git clone https://github.com/tuandzuong/claude-codex-telegram.git
cd claude-codex-telegram
cp .env.example .env
nano .env
```

### 2. Configure Telegram access

Create a Telegram bot with [@BotFather](https://t.me/botfather), then put the token in `TELEGRAM_BOT_TOKEN`.

Get your Telegram user ID from [@userinfobot](https://t.me/userinfobot), then put it in `ALLOWED_USER_IDS`. Multiple users can be configured with comma-separated IDs.

### 3. Authenticate the CLIs

Run these once on the VPS:

```bash
# Claude Code
claude /login

# OpenAI Codex
codex auth login
```

### 4. Deploy

```bash
bash deploy.sh
```

View logs:

```bash
pm2 logs claude-codex-telegram
```

## Environment Variables

See [.env.example](.env.example) for the complete template.

| Variable | Required | Description |
| --- | --- | --- |
| `TELEGRAM_BOT_TOKEN` | Yes | Telegram bot token from @BotFather. |
| `ALLOWED_USER_IDS` | Yes | Comma-separated Telegram user IDs allowed to use the bot. |
| `ANTHROPIC_API_KEY` | Provider-specific | Required when using Claude Code. |
| `OPENAI_API_KEY` | Provider-specific | Required when using OpenAI Codex. |
| `DEFAULT_WORK_DIR` | No | Default working directory. Defaults to `/www/wwwroot`. |
| `CODEX_PATH` | No | Custom path to the Codex binary if it is not in `PATH`. |
| `DEBUG` | No | Set to `true` to print raw JSON stream events in logs. |

## Telegram Commands

### Provider and Model

| Command | Description |
| --- | --- |
| `/provider claude` | Switch to Claude Code. |
| `/provider codex` | Switch to OpenAI Codex. |
| `/model` | Select a model with an inline keyboard. |

### Mode

| Command | Description |
| --- | --- |
| `/agent` | Agent mode: read files, edit code, write files, and run commands. |
| `/plan` | Plan mode: read-only analysis and planning. |

### Navigation and Session

| Command | Description |
| --- | --- |
| `/pwd` | Show the current working directory. |
| `/cd project-name` | Switch to `/www/wwwroot/project-name`. |
| `/cd /absolute/path` | Switch to an absolute directory path. |
| `/status` | Show the active provider, model, mode, and working directory. |
| `/reset` | Start a new session and clear the current context. |

### Scheduled Prompts

| Command | Description |
| --- | --- |
| `/chat 5:00 Your prompt` | Run a prompt every day at 5:00. |
| `/chat list` | List scheduled prompts. |
| `/chat del 1` | Delete scheduled prompt number 1. |

## Example Prompts

```text
Fix the bug in index.php
Create a JWT login API endpoint
Check today's PHP error logs
Optimize the SQL query in UserModel.php
Review this project and suggest a deployment checklist
```

## Project Structure

```text
claude-codex-telegram/
├── main.go          # Bot logic
├── deploy.sh        # Build and PM2 deployment script
├── go.mod / go.sum
├── .env             # Local configuration, not committed
├── .env.example     # Configuration template
└── data/
    ├── sessions.db  # SQLite session storage, created at runtime
    └── state.json   # Last active working directory, created at runtime
```

## Debugging

```bash
pm2 logs claude-codex-telegram

# Enable raw stream logging
DEBUG=true pm2 restart claude-codex-telegram --update-env
```

## Security Notes

- Keep `.env` private.
- Restrict `ALLOWED_USER_IDS` to trusted Telegram accounts.
- Run the bot on a VPS/user account with permissions appropriate for the projects it can modify.
- Prefer `/plan` mode when you want analysis without file edits or command execution.

## License

MIT

---

# Tiếng Việt

[English](#claude-codex-telegram) | **Tiếng Việt**

Bot Telegram an toàn để điều khiển VPS bằng AI agent. Dự án cho phép bạn chạy **Claude Code** và **OpenAI Codex** ngay trong Telegram, chuyển provider khi cần, xem phản hồi streaming theo thời gian thực, đọc file, sửa code, chạy lệnh shell và đặt lịch tự động.

## Tính năng

- **Hai provider AI:** chuyển đổi giữa Claude Code và OpenAI Codex bằng một lệnh.
- **Streaming thời gian thực:** xem phản hồi ngay trong lúc agent đang xử lý.
- **Hỗ trợ nhiều model:** chọn Claude Sonnet / Opus / Haiku hoặc model Codex từ Telegram.
- **Session liên tục:** giữ ngữ cảnh giữa các tin nhắn trong cùng một phiên.
- **Chế độ Agent và Plan:** cho phép đọc/sửa/chạy lệnh, hoặc giới hạn ở chế độ chỉ đọc và lập kế hoạch.
- **Điều hướng nhiều project:** đổi thư mục làm việc hiện tại bằng `/cd`.
- **Lịch chạy hằng ngày:** đặt prompt nhắc việc hoặc tự động hóa vào một giờ cố định mỗi ngày.
- **Kiểm soát truy cập:** chỉ Telegram user ID được cấu hình mới có thể dùng bot.

## Yêu cầu

- Go 1.22+
- PM2: `npm install -g pm2`
- Claude Code CLI: [hướng dẫn cài đặt](https://docs.anthropic.com/claude-code)
- OpenAI Codex CLI: [repository](https://github.com/openai/codex)
- Telegram bot token từ [@BotFather](https://t.me/botfather)

## Cài đặt

### 1. Clone repository

```bash
git clone https://github.com/tuandzuong/claude-codex-telegram.git
cd claude-codex-telegram
cp .env.example .env
nano .env
```

### 2. Cấu hình quyền truy cập Telegram

Tạo bot Telegram bằng [@BotFather](https://t.me/botfather), sau đó điền token vào `TELEGRAM_BOT_TOKEN`.

Lấy Telegram user ID của bạn từ [@userinfobot](https://t.me/userinfobot), sau đó điền vào `ALLOWED_USER_IDS`. Nếu có nhiều người dùng, nhập các ID cách nhau bằng dấu phẩy.

### 3. Đăng nhập các CLI

Chạy một lần trên VPS:

```bash
# Claude Code
claude /login

# OpenAI Codex
codex auth login
```

### 4. Deploy

```bash
bash deploy.sh
```

Xem log:

```bash
pm2 logs claude-codex-telegram
```

## Biến môi trường

Xem [.env.example](.env.example) để biết mẫu cấu hình đầy đủ.

| Biến | Bắt buộc | Mô tả |
| --- | --- | --- |
| `TELEGRAM_BOT_TOKEN` | Có | Token Telegram bot từ @BotFather. |
| `ALLOWED_USER_IDS` | Có | Danh sách Telegram user ID được phép dùng bot, cách nhau bằng dấu phẩy. |
| `ANTHROPIC_API_KEY` | Theo provider | Cần khi dùng Claude Code. |
| `OPENAI_API_KEY` | Theo provider | Cần khi dùng OpenAI Codex. |
| `DEFAULT_WORK_DIR` | Không | Thư mục làm việc mặc định. Mặc định là `/www/wwwroot`. |
| `CODEX_PATH` | Không | Đường dẫn tùy chỉnh tới binary Codex nếu không có trong `PATH`. |
| `DEBUG` | Không | Đặt `true` để in raw JSON stream events ra log. |

## Lệnh Telegram

### Provider và Model

| Lệnh | Mô tả |
| --- | --- |
| `/provider claude` | Chuyển sang Claude Code. |
| `/provider codex` | Chuyển sang OpenAI Codex. |
| `/model` | Chọn model bằng inline keyboard. |

### Chế độ

| Lệnh | Mô tả |
| --- | --- |
| `/agent` | Chế độ Agent: đọc file, sửa code, ghi file và chạy lệnh. |
| `/plan` | Chế độ Plan: chỉ đọc, phân tích và lập kế hoạch. |

### Điều hướng và Session

| Lệnh | Mô tả |
| --- | --- |
| `/pwd` | Xem thư mục làm việc hiện tại. |
| `/cd ten-project` | Chuyển sang `/www/wwwroot/ten-project`. |
| `/cd /duong/dan/tuyet/doi` | Chuyển sang một đường dẫn tuyệt đối. |
| `/status` | Xem provider, model, chế độ và thư mục làm việc hiện tại. |
| `/reset` | Bắt đầu session mới và xóa ngữ cảnh hiện tại. |

### Lịch chạy prompt

| Lệnh | Mô tả |
| --- | --- |
| `/chat 5:00 Noi dung prompt` | Chạy prompt mỗi ngày lúc 5:00. |
| `/chat list` | Xem danh sách prompt đã đặt lịch. |
| `/chat del 1` | Xóa prompt số 1 trong danh sách. |

## Ví dụ Prompt

```text
Sửa lỗi trong file index.php
Tạo API endpoint đăng nhập với JWT
Kiểm tra PHP error log hôm nay
Tối ưu query SQL trong UserModel.php
Review project này và đề xuất checklist deploy
```

## Cấu trúc dự án

```text
claude-codex-telegram/
├── main.go          # Logic chính của bot
├── deploy.sh        # Script build và deploy bằng PM2
├── go.mod / go.sum
├── .env             # Cấu hình local, không commit
├── .env.example     # File mẫu cấu hình
└── data/
    ├── sessions.db  # SQLite lưu session, tự tạo khi chạy
    └── state.json   # Thư mục làm việc gần nhất, tự tạo khi chạy
```

## Debug

```bash
pm2 logs claude-codex-telegram

# Bật raw stream logging
DEBUG=true pm2 restart claude-codex-telegram --update-env
```

## Lưu ý bảo mật

- Không public file `.env`.
- Chỉ thêm Telegram user ID đáng tin cậy vào `ALLOWED_USER_IDS`.
- Chạy bot bằng user VPS có quyền phù hợp với các project mà bot được phép chỉnh sửa.
- Dùng `/plan` khi bạn chỉ muốn phân tích mà không sửa file hoặc chạy lệnh.

## License

MIT
