package main

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
	"github.com/joho/godotenv"
	_ "modernc.org/sqlite"
)

var cdRe = regexp.MustCompile(`\bcd\s+(/[^\s&;|"'\\]+)`)

// ─── Config ───────────────────────────────────────────────────────────────────

type Config struct {
	TelegramToken  string
	AllowedUserIDs map[int64]bool
	DefaultWorkDir string
	AgentTimeout   time.Duration
}

// ─── Session ──────────────────────────────────────────────────────────────────

type Session struct {
	SessionID string
	WorkDir   string
	Model     string
	Mode      string
	Provider  string // "claude" | "codex"
}

// ─── Model registry ───────────────────────────────────────────────────────────

type ModelInfo struct {
	Key   string // short key stored in DB
	ID    string // full model ID passed to CLI
	Label string // button label
}

var providerModels = map[string][]ModelInfo{
	"claude": {
		{Key: "sonnet", ID: "claude-sonnet-4-6", Label: "Sonnet ⚡"},
		{Key: "opus", ID: "claude-opus-4-8", Label: "Opus 🧠"},
		{Key: "haiku", ID: "claude-haiku-4-5-20251001", Label: "Haiku 🚀"},
	},
	"codex": {
		{Key: "default", ID: "", Label: "Default"},
		{Key: "gpt-5.5", ID: "gpt-5.5", Label: "gpt-5.5"},
		{Key: "gpt-5.4", ID: "gpt-5.4", Label: "gpt-5.4"},
	},
}

var providerDefaults = map[string]string{
	"claude": "sonnet",
	"codex":  "default",
}

func resolveModelID(provider, key string) string {
	for _, m := range providerModels[provider] {
		if m.Key == key {
			return m.ID
		}
	}
	if provider == "codex" {
		return "o4-mini"
	}
	return "claude-sonnet-4-6"
}

func effectiveProvider(sess *Session) string {
	if sess.Provider == "" {
		return "claude"
	}
	return sess.Provider
}

func effectiveModel(sess *Session) string {
	provider := effectiveProvider(sess)
	if sess.Model == "" {
		return providerDefaults[provider]
	}
	for _, m := range providerModels[provider] {
		if m.Key == sess.Model {
			return sess.Model
		}
	}
	return providerDefaults[provider]
}

// ─── Claude stream-json types ─────────────────────────────────────────────────

type ClaudeStreamEvent struct {
	Type      string          `json:"type"`
	SessionID string          `json:"session_id"`
	Message   json.RawMessage `json:"message"`
	Result    string          `json:"result"`
	IsError   bool            `json:"is_error"`
}

type AssistantMessage struct {
	Content []ContentBlock `json:"content"`
}

type ContentBlock struct {
	Type  string          `json:"type"`
	Text  string          `json:"text"`
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

// ─── Codex JSONL types ────────────────────────────────────────────────────────

type CodexEvent struct {
	Type     string      `json:"type"`
	ThreadID string      `json:"thread_id"`
	Item     *CodexItem  `json:"item,omitempty"`
	Error    *CodexError `json:"error,omitempty"`
	Message  string      `json:"message"`
}

type CodexItem struct {
	Type      string          `json:"type"`
	Role      string          `json:"role"`
	Name      string          `json:"name"`
	Text      string          `json:"text"`
	Arguments json.RawMessage `json:"arguments"`
	Content   []CodexContent  `json:"content"`
}

type CodexContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type CodexError struct {
	Message string `json:"message"`
}

// ─── Mode ─────────────────────────────────────────────────────────────────────

var modeTools = map[string]string{
	"agent": "Bash,Read,Edit,Write,Glob,Grep,LS",
	"plan":  "Read,Glob,Grep,LS",
}

// ─── State (thư mục làm việc cuối) ───────────────────────────────────────────

type State struct {
	WorkDir string `json:"work_dir"`
}

func saveState(workDir string) {
	data, _ := json.Marshal(State{WorkDir: workDir})
	os.WriteFile("data/state.json", data, 0644)
}

func loadState() string {
	data, err := os.ReadFile("data/state.json")
	if err != nil {
		return ""
	}
	var s State
	json.Unmarshal(data, &s)
	return s.WorkDir
}

// ─── Globals ──────────────────────────────────────────────────────────────────

var (
	cfg Config
	db  *sql.DB
)

// ─── Main ─────────────────────────────────────────────────────────────────────

func main() {
	_ = godotenv.Load()

	cfg = Config{
		TelegramToken:  mustEnv("TELEGRAM_BOT_TOKEN"),
		DefaultWorkDir: getEnv("DEFAULT_WORK_DIR", "/www/wwwroot"),
		AllowedUserIDs: parseIDs(os.Getenv("ALLOWED_USER_IDS")),
		AgentTimeout:   parseAgentTimeout(),
	}

	initDB()

	bot, err := tgbotapi.NewBotAPI(cfg.TelegramToken)
	if err != nil {
		log.Fatal("Bot init failed:", err)
	}

	bot.Request(tgbotapi.DeleteWebhookConfig{DropPendingUpdates: false})
	registerCommands(bot)

	log.Printf("✅ Started: @%s | work dir: %s", bot.Self.UserName, cfg.DefaultWorkDir)

	go scheduler(bot)

	u := tgbotapi.NewUpdate(0)
	u.Timeout = 60
	for update := range bot.GetUpdatesChan(u) {
		if update.Message != nil {
			go handle(bot, update.Message)
		} else if update.CallbackQuery != nil {
			go handleCallback(bot, update.CallbackQuery)
		}
	}
}

// ─── Callback handler (inline keyboard) ──────────────────────────────────────

func handleCallback(bot *tgbotapi.BotAPI, cq *tgbotapi.CallbackQuery) {
	// Ack ngay để Telegram không hiện loading
	bot.Request(tgbotapi.NewCallback(cq.ID, ""))

	if !cfg.AllowedUserIDs[cq.From.ID] {
		return
	}

	data := cq.Data
	chatID := cq.Message.Chat.ID

	if data == "noop" {
		return
	}

	if strings.HasPrefix(data, "model:") {
		// Format: model:<provider>:<key>
		parts := strings.SplitN(data, ":", 3)
		if len(parts) != 3 {
			return
		}
		provider, key := parts[1], parts[2]

		models, ok := providerModels[provider]
		if !ok {
			return
		}
		var modelLabel string
		for _, m := range models {
			if m.Key == key {
				modelLabel = m.Label
				break
			}
		}
		if modelLabel == "" {
			return
		}

		sess := getSession(chatID)
		if sess.Provider != provider {
			sess.Provider = provider
			sess.SessionID = "" // reset context khi đổi provider
		}
		sess.Model = key
		saveSession(chatID, sess)

		edit := tgbotapi.NewEditMessageText(chatID, cq.Message.MessageID,
			fmt.Sprintf("✅ Provider: *%s* · Model: `%s`", provider, escCode(modelLabel)))
		edit.ParseMode = tgbotapi.ModeMarkdown
		bot.Request(edit)
	}
}

// ─── Message handler ──────────────────────────────────────────────────────────

func handle(bot *tgbotapi.BotAPI, msg *tgbotapi.Message) {
	chatID := msg.Chat.ID
	if !cfg.AllowedUserIDs[msg.From.ID] {
		return
	}

	text := strings.TrimSpace(msg.Text)
	if text == "" {
		return
	}

	sess := getSession(chatID)

	switch {
	case text == "/start" || text == "/help":
		send(bot, chatID, helpText())
		return

	case text == "/reset":
		resetSession(chatID)
		send(bot, chatID, "✅ Session đã reset. Thư mục: `"+escCode(cfg.DefaultWorkDir)+"`")
		return

	case text == "/pwd":
		send(bot, chatID, "📁 `"+escCode(sess.WorkDir)+"`")
		return

	case strings.HasPrefix(text, "/cd "):
		dir := strings.TrimSpace(strings.TrimPrefix(text, "/cd "))
		changeDir(bot, chatID, sess, dir)
		return

	case strings.HasPrefix(text, "/provider"):
		arg := strings.TrimSpace(strings.TrimPrefix(text, "/provider"))
		setProvider(bot, chatID, sess, arg)
		return

	case strings.HasPrefix(text, "/model"):
		arg := strings.TrimSpace(strings.TrimPrefix(text, "/model"))
		if arg == "" {
			sendModelKeyboard(bot, chatID, sess)
		} else {
			setModel(bot, chatID, sess, arg)
		}
		return

	case text == "/agent":
		sess.Mode = "agent"
		saveSession(chatID, sess)
		send(bot, chatID, "🤖 Chế độ *Agent* — Claude có thể đọc, sửa file và chạy lệnh.")
		return

	case text == "/plan":
		sess.Mode = "plan"
		saveSession(chatID, sess)
		send(bot, chatID, "📋 Chế độ *Plan* — chỉ đọc file và lập kế hoạch, không thực thi.")
		return

	case text == "/chat" || strings.HasPrefix(text, "/chat "):
		arg := strings.TrimSpace(strings.TrimPrefix(text, "/chat"))
		handleChat(bot, chatID, msg.From.ID, sess, arg)
		return

	case text == "/status":
		provider := effectiveProvider(sess)
		model := effectiveModel(sess)
		mode := sess.Mode
		if mode == "" {
			mode = "agent"
		}
		send(bot, chatID, "📍 *Trạng thái hiện tại:*\n"+
			"• Provider: `"+escCode(provider)+"`\n"+
			"• Model: `"+escCode(model)+"`\n"+
			"• Chế độ: `"+escCode(mode)+"`\n"+
			"• Thư mục: `"+escCode(sess.WorkDir)+"`")
		return
	}

	runPromptInChat(bot, chatID, sess, text, true)
}

func runPromptInChat(bot *tgbotapi.BotAPI, chatID int64, sess *Session, text string, persistSession bool) {
	// Typing indicator
	done := make(chan struct{})
	go func() {
		ticker := time.NewTicker(4 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				bot.Send(tgbotapi.NewChatAction(chatID, tgbotapi.ChatTyping))
			case <-done:
				return
			}
		}
	}()
	bot.Send(tgbotapi.NewChatAction(chatID, tgbotapi.ChatTyping))

	ph := tgbotapi.NewMessage(chatID, "⌛")
	ph.ParseMode = tgbotapi.ModeMarkdown
	placeholder, _ := bot.Send(ph)
	msgID := placeholder.MessageID

	var (
		streamBuf  strings.Builder
		lastEdit   time.Time
		editTicker = time.NewTicker(500 * time.Millisecond)
	)

	go func() {
		for range editTicker.C {
			cur := streamBuf.String()
			if cur != "" && time.Since(lastEdit) >= 450*time.Millisecond {
				editMsg(bot, chatID, msgID, cur+"▌") // plain text khi stream
				lastEdit = time.Now()
			}
		}
	}()

	onChunk := func(chunk string) {
		streamBuf.WriteString(chunk)
	}

	sessionID, newWorkDir, actions, err := runProvider(text, sess, onChunk)
	editTicker.Stop()
	close(done)

	if err != nil {
		editMsgMarkdown(bot, chatID, msgID, "❌ Lỗi: "+err.Error())
		return
	}

	if sessionID != "" && sessionID != sess.SessionID {
		sess.SessionID = sessionID
	}
	if newWorkDir != "" && newWorkDir != sess.WorkDir {
		sess.WorkDir = newWorkDir
		if persistSession {
			saveState(newWorkDir)
		}
	}
	if persistSession && (sessionID != "" || newWorkDir != "") {
		saveSession(chatID, sess)
	}

	finalText := streamBuf.String()
	if finalText == "" {
		finalText = "✅ Xong!"
	}
	if len(actions) > 0 {
		finalText += "\n\n─────────────\n🔧 Đã thực hiện:\n" + strings.Join(actions, "\n")
	}

	if len([]rune(finalText)) <= 4000 {
		editMsgMarkdown(bot, chatID, msgID, finalText)
	} else {
		runes := []rune(finalText)
		editMsgMarkdown(bot, chatID, msgID, string(runes[:4000]))
		sendLong(bot, chatID, string(runes[4000:]))
	}
}

// ─── Provider dispatcher ──────────────────────────────────────────────────────

func runProvider(prompt string, sess *Session, onChunk func(string)) (sessionID, newWorkDir string, actions []string, err error) {
	if effectiveProvider(sess) == "codex" {
		return runCodex(prompt, sess, onChunk)
	}
	return runClaude(prompt, sess, onChunk)
}

// ─── Claude runner ────────────────────────────────────────────────────────────

func runClaude(prompt string, sess *Session, onChunk func(string)) (sessionID, newWorkDir string, actions []string, err error) {
	tools := modeTools[sess.Mode]
	if tools == "" {
		tools = modeTools["agent"]
	}
	modelID := resolveModelID("claude", effectiveModel(sess))

	args := []string{
		"--print",
		"--output-format", "stream-json",
		"--verbose",
		"--model", modelID,
		"--allowedTools", tools,
	}
	if sess.SessionID != "" {
		args = append(args, "--resume", sess.SessionID)
	}

	cmd, ctx, cancel := agentCommand("claude", args...)
	defer cancel()
	cmd.Dir = sess.WorkDir
	cmd.Env = os.Environ()
	cmd.Stdin = strings.NewReader(prompt)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return
	}
	stderr, _ := cmd.StderrPipe()

	if err = cmd.Start(); err != nil {
		return
	}

	debug := os.Getenv("DEBUG") == "true"

	var stderrBuf strings.Builder
	go func() {
		buf := bufio.NewScanner(stderr)
		for buf.Scan() {
			line := buf.Text()
			stderrBuf.WriteString(line + "\n")
			if debug {
				log.Println("[claude stderr]", line)
			}
		}
	}()

	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 4*1024*1024), 4*1024*1024)

	var assistantText strings.Builder

	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			continue
		}
		if debug {
			log.Println("[claude stream]", line)
		}

		var event ClaudeStreamEvent
		if jsonErr := json.Unmarshal([]byte(line), &event); jsonErr != nil {
			continue
		}

		switch event.Type {
		case "system":
			if event.SessionID != "" {
				sessionID = event.SessionID
			}

		case "assistant":
			var amsg AssistantMessage
			if jsonErr := json.Unmarshal(event.Message, &amsg); jsonErr == nil {
				if assistantText.Len() > 0 && !strings.HasSuffix(assistantText.String(), "\n") {
					assistantText.WriteString("\n\n")
					if onChunk != nil {
						onChunk("\n\n")
					}
				}
				for _, block := range amsg.Content {
					switch block.Type {
					case "text":
						assistantText.WriteString(block.Text)
						if onChunk != nil {
							onChunk(block.Text)
						}
					case "tool_use":
						if action := claudeToolAction(block); action != "" {
							actions = append(actions, action)
						}
						if block.Name == "Bash" {
							var input struct {
								Command string `json:"command"`
							}
							json.Unmarshal(block.Input, &input)
							if m := cdRe.FindStringSubmatch(input.Command); len(m) > 1 {
								newWorkDir = m[1]
							}
						}
					}
				}
			}

		case "result":
			if event.SessionID != "" {
				sessionID = event.SessionID
			}
			if event.IsError {
				err = fmt.Errorf("%s", event.Result)
				cmd.Wait()
				return
			}
		}
	}

	if waitErr := cmd.Wait(); waitErr != nil {
		if ctx.Err() == context.DeadlineExceeded {
			err = fmt.Errorf("claude timed out after %s. Tăng AGENT_TIMEOUT_SECONDS nếu tác vụ cần lâu hơn", cfg.AgentTimeout)
			return
		}
		if debug {
			log.Printf("[claude exit] %v | stderr: %s", waitErr, stderrBuf.String())
		}
		if assistantText.Len() == 0 {
			err = fmt.Errorf("claude exited: %v", waitErr)
			return
		}
	}

	if assistantText.Len() == 0 && stderrBuf.Len() > 0 {
		err = fmt.Errorf("claude error: %s", strings.TrimSpace(stderrBuf.String()))
	}

	return
}

// ─── Codex runner ─────────────────────────────────────────────────────────────

func codexBin() string {
	if p := os.Getenv("CODEX_PATH"); p != "" {
		return p
	}
	// try PATH first, then known install location
	if path, err := exec.LookPath("codex"); err == nil {
		return path
	}
	return "/home/dev/.codex/packages/standalone/releases/0.141.0-x86_64-unknown-linux-musl/bin/codex"
}

func runCodex(prompt string, sess *Session, onChunk func(string)) (sessionID, newWorkDir string, actions []string, err error) {
	modelID := resolveModelID("codex", effectiveModel(sess))

	baseFlags := []string{
		"--json", "--skip-git-repo-check",
		"--dangerously-bypass-approvals-and-sandbox",
	}
	if modelID != "" {
		baseFlags = append(baseFlags, "-m", modelID)
	}

	var args []string
	if sess.SessionID != "" {
		args = append([]string{"exec", "resume", sess.SessionID}, baseFlags...)
	} else {
		args = append([]string{"exec"}, baseFlags...)
	}
	args = append(args, prompt)

	cmd, ctx, cancel := agentCommand(codexBin(), args...)
	defer cancel()
	cmd.Dir = sess.WorkDir
	cmd.Env = os.Environ()
	cmd.Stdin = strings.NewReader("")

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return
	}
	stderr, _ := cmd.StderrPipe()

	if err = cmd.Start(); err != nil {
		return
	}

	debug := os.Getenv("DEBUG") == "true"

	var stderrBuf strings.Builder
	go func() {
		buf := bufio.NewScanner(stderr)
		for buf.Scan() {
			line := buf.Text()
			// skip informational stdin messages
			if strings.Contains(line, "from stdin") {
				continue
			}
			stderrBuf.WriteString(line + "\n")
			if debug {
				log.Println("[codex stderr]", line)
			}
		}
	}()

	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 4*1024*1024), 4*1024*1024)

	var assistantText strings.Builder
	appendCodexMessage := func(text string) {
		if text == "" {
			return
		}
		if assistantText.Len() > 0 {
			current := assistantText.String()
			separator := "\n\n"
			if strings.HasSuffix(current, "\n\n") {
				separator = ""
			} else if strings.HasSuffix(current, "\n") {
				separator = "\n"
			}
			assistantText.WriteString(separator)
			if onChunk != nil && separator != "" {
				onChunk(separator)
			}
		}
		assistantText.WriteString(text)
		if onChunk != nil {
			onChunk(text)
		}
	}

	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			continue
		}
		if debug {
			log.Println("[codex stream]", line)
		}

		var event CodexEvent
		if jsonErr := json.Unmarshal([]byte(line), &event); jsonErr != nil {
			continue
		}

		switch event.Type {
		case "thread.started":
			if event.ThreadID != "" {
				sessionID = event.ThreadID
			}

		case "item.completed":
			if event.Item == nil {
				continue
			}
			switch event.Item.Type {
			case "agent_message", "message":
				var messageText strings.Builder
				// direct text field (codex >= 0.141)
				if event.Item.Text != "" {
					messageText.WriteString(event.Item.Text)
				}
				// fallback: content array
				for _, c := range event.Item.Content {
					if c.Type == "output_text" && c.Text != "" {
						messageText.WriteString(c.Text)
					}
				}
				appendCodexMessage(messageText.String())
			case "function_call":
				if action := codexToolAction(event.Item); action != "" {
					actions = append(actions, action)
				}
				if event.Item.Name == "shell" {
					var input struct {
						Command string `json:"command"`
					}
					json.Unmarshal(event.Item.Arguments, &input)
					if m := cdRe.FindStringSubmatch(input.Command); len(m) > 1 {
						newWorkDir = m[1]
					}
				}
			}

		case "turn.failed":
			msg := "turn failed"
			if event.Error != nil && event.Error.Message != "" {
				msg = event.Error.Message
			}
			err = fmt.Errorf("codex: %s", msg)
			cmd.Wait()
			return

		case "error":
			if event.Message != "" {
				err = fmt.Errorf("codex: %s", event.Message)
				cmd.Wait()
				return
			}
		}
	}

	if waitErr := cmd.Wait(); waitErr != nil {
		if ctx.Err() == context.DeadlineExceeded {
			err = fmt.Errorf("codex timed out after %s. Tăng AGENT_TIMEOUT_SECONDS nếu tác vụ cần lâu hơn", cfg.AgentTimeout)
			return
		}
		if debug {
			log.Printf("[codex exit] %v | stderr: %s", waitErr, stderrBuf.String())
		}
		if assistantText.Len() == 0 {
			err = fmt.Errorf("codex exited: %v", waitErr)
			return
		}
	}

	if assistantText.Len() == 0 && stderrBuf.Len() > 0 {
		err = fmt.Errorf("codex error: %s", strings.TrimSpace(stderrBuf.String()))
	}

	return
}

// ─── Tool action formatters ───────────────────────────────────────────────────

func claudeToolAction(block ContentBlock) string {
	switch block.Name {
	case "Bash":
		var input struct {
			Command string `json:"command"`
		}
		json.Unmarshal(block.Input, &input)
		cmd := input.Command
		if len(cmd) > 60 {
			cmd = cmd[:57] + "..."
		}
		return "• `$ " + escCode(cmd) + "`"

	case "Read":
		var input struct {
			FilePath string `json:"file_path"`
		}
		json.Unmarshal(block.Input, &input)
		return "• Đọc: `" + escCode(input.FilePath) + "`"

	case "Edit":
		var input struct {
			FilePath string `json:"file_path"`
		}
		json.Unmarshal(block.Input, &input)
		return "• ✏️ Sửa: `" + escCode(input.FilePath) + "`"

	case "Write":
		var input struct {
			FilePath string `json:"file_path"`
		}
		json.Unmarshal(block.Input, &input)
		return "• 📄 Tạo: `" + escCode(input.FilePath) + "`"

	case "Glob", "Grep", "LS":
		return "• 🔍 Tìm kiếm file"
	}
	return ""
}

func codexToolAction(item *CodexItem) string {
	switch item.Name {
	case "shell":
		var input struct {
			Command string `json:"command"`
		}
		json.Unmarshal(item.Arguments, &input)
		cmd := input.Command
		if len(cmd) > 60 {
			cmd = cmd[:57] + "..."
		}
		return "• `$ " + escCode(cmd) + "`"

	case "str_replace_editor", "create_file":
		var input struct {
			Path string `json:"path"`
		}
		json.Unmarshal(item.Arguments, &input)
		if input.Path != "" {
			return "• ✏️ `" + escCode(input.Path) + "`"
		}
	}
	return ""
}

// ─── Provider / Model commands ────────────────────────────────────────────────

func setProvider(bot *tgbotapi.BotAPI, chatID int64, sess *Session, name string) {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		send(bot, chatID, "❌ Dùng: `/provider claude` hoặc `/provider codex`")
		return
	}
	if _, ok := providerModels[name]; !ok {
		send(bot, chatID, "❌ Provider không hợp lệ. Dùng: `claude` hoặc `codex`")
		return
	}
	if sess.Provider == name {
		send(bot, chatID, "ℹ️ Đang dùng provider `"+escCode(name)+"` rồi.")
		return
	}
	sess.Provider = name
	sess.Model = providerDefaults[name]
	sess.SessionID = ""
	saveSession(chatID, sess)
	send(bot, chatID, "✅ Đã chuyển sang *"+name+"* · Model mặc định: `"+escCode(sess.Model)+"`")
}

func setModel(bot *tgbotapi.BotAPI, chatID int64, sess *Session, name string) {
	name = strings.ToLower(strings.TrimSpace(name))
	provider := effectiveProvider(sess)

	for _, m := range providerModels[provider] {
		if m.Key == name {
			sess.Model = name
			saveSession(chatID, sess)
			send(bot, chatID, "✅ Model: `"+escCode(m.ID)+"`")
			return
		}
	}

	var keys []string
	for _, m := range providerModels[provider] {
		keys = append(keys, "`"+m.Key+"`")
	}
	send(bot, chatID, "❌ Model không hợp lệ cho provider `"+provider+"`. Dùng: "+strings.Join(keys, ", "))
}

func sendModelKeyboard(bot *tgbotapi.BotAPI, chatID int64, sess *Session) {
	curProvider := effectiveProvider(sess)
	curModel := effectiveModel(sess)

	var rows [][]tgbotapi.InlineKeyboardButton

	for _, provider := range []string{"claude", "codex"} {
		// Header không bấm được
		header := "── Claude ──"
		if provider == "codex" {
			header = "── Codex / OpenAI ──"
		}
		rows = append(rows, tgbotapi.NewInlineKeyboardRow(
			tgbotapi.NewInlineKeyboardButtonData(header, "noop"),
		))

		// Model buttons
		var row []tgbotapi.InlineKeyboardButton
		for _, m := range providerModels[provider] {
			label := m.Label
			if provider == curProvider && m.Key == curModel {
				label = "✓ " + label
			}
			row = append(row, tgbotapi.NewInlineKeyboardButtonData(label, "model:"+provider+":"+m.Key))
		}
		rows = append(rows, row)
	}

	keyboard := tgbotapi.NewInlineKeyboardMarkup(rows...)
	msg := tgbotapi.NewMessage(chatID, "🤖 Chọn provider và model:")
	msg.ReplyMarkup = keyboard
	bot.Send(msg)
}

// ─── Schedule handler ─────────────────────────────────────────────────────────

func handleChat(bot *tgbotapi.BotAPI, chatID, userID int64, sess *Session, arg string) {
	switch {
	case arg == "" || arg == "list":
		listSchedules(bot, chatID)
		return

	case strings.HasPrefix(arg, "del "):
		idStr := strings.TrimSpace(strings.TrimPrefix(arg, "del "))
		id, err := strconv.Atoi(idStr)
		if err != nil {
			send(bot, chatID, "❌ ID không hợp lệ. Dùng: `/chat del 1`")
			return
		}
		res, _ := db.Exec(`DELETE FROM schedules WHERE id = ? AND chat_id = ?`, id, chatID)
		if n, _ := res.RowsAffected(); n == 0 {
			send(bot, chatID, "❌ Không tìm thấy lịch số "+strconv.Itoa(id)+".")
			return
		}
		send(bot, chatID, "🗑️ Đã xóa lịch số "+strconv.Itoa(id)+".")
		return
	}

	parts := strings.SplitN(arg, " ", 2)
	if len(parts) < 2 {
		send(bot, chatID, "❌ Thiếu nội dung. Cú pháp: `/chat 5:00 Xin chào`")
		return
	}
	hh, mm, ok := parseHM(parts[0])
	if !ok {
		send(bot, chatID, "❌ Giờ không hợp lệ. Ví dụ: `/chat 5:00 Xin chào`")
		return
	}
	message := strings.TrimSpace(parts[1])
	message = strings.Trim(message, "\"'")
	if message == "" {
		send(bot, chatID, "❌ Nội dung trống.")
		return
	}

	provider := effectiveProvider(sess)
	model := effectiveModel(sess)
	mode := sess.Mode
	if mode == "" {
		mode = "agent"
	}
	workDir := sess.WorkDir
	if workDir == "" {
		workDir = cfg.DefaultWorkDir
	}

	db.Exec(
		`INSERT INTO schedules (chat_id, user_id, hour, minute, message, provider, model, mode, work_dir)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		chatID, userID, hh, mm, message, provider, model, mode, workDir)

	send(bot, chatID, fmt.Sprintf("⏰ Đã đặt lịch: mỗi ngày lúc `%02d:%02d` sẽ gửi \"%s\".\n"+
		"• Provider: `%s` · Model: `%s` · Mode: `%s`\n"+
		"_Usage sẽ reset sau 5 giờ kể từ thời điểm này._\n"+
		"Xem lịch: `/chat list` · Xóa: `/chat del <id>`",
		hh, mm, message, escCode(provider), escCode(model), escCode(mode)))
}

func listSchedules(bot *tgbotapi.BotAPI, chatID int64) {
	rows, err := db.Query(
		`SELECT id, hour, minute, message, provider, model, mode
		 FROM schedules WHERE chat_id = ? ORDER BY hour, minute`,
		chatID)
	if err != nil {
		send(bot, chatID, "❌ Lỗi đọc lịch.")
		return
	}
	defer rows.Close()

	var b strings.Builder
	b.WriteString("⏰ *Lịch chat hằng ngày:*\n")
	count := 0
	for rows.Next() {
		var id, hh, mm int
		var message string
		var provider, model, mode sql.NullString
		rows.Scan(&id, &hh, &mm, &message, &provider, &model, &mode)
		providerText := provider.String
		modelText := model.String
		modeText := mode.String
		if !provider.Valid || providerText == "" {
			providerText = "current"
		}
		if !model.Valid || modelText == "" {
			modelText = "current"
		}
		if !mode.Valid || modeText == "" {
			modeText = "agent"
		}
		b.WriteString(fmt.Sprintf("• `#%d` `%02d:%02d` — \"%s\"\n  `%s` · `%s` · `%s`\n",
			id, hh, mm, message, escCode(providerText), escCode(modelText), escCode(modeText)))
		count++
	}
	if count == 0 {
		send(bot, chatID, "⏰ Chưa có lịch nào.\nĐặt lịch: `/chat 5:00 Xin chào`")
		return
	}
	b.WriteString("\nXóa: `/chat del <id>`")
	send(bot, chatID, b.String())
}

func scheduler(bot *tgbotapi.BotAPI) {
	fired := make(map[string]bool)
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	for range ticker.C {
		now := time.Now()
		minuteKey := now.Format("2006-01-02 15:04")

		rows, err := db.Query(
			`SELECT id, chat_id, user_id, message, provider, model, mode, work_dir
			 FROM schedules WHERE hour = ? AND minute = ?`,
			now.Hour(), now.Minute())
		if err != nil {
			continue
		}
		for rows.Next() {
			var id int
			var chatID, userID int64
			var message string
			var provider, model, mode, workDir sql.NullString
			rows.Scan(&id, &chatID, &userID, &message, &provider, &model, &mode, &workDir)

			fk := fmt.Sprintf("%d@%s", id, minuteKey)
			if fired[fk] {
				continue
			}
			fired[fk] = true

			sess := getSession(chatID)
			if provider.Valid && provider.String != "" {
				sess.Provider = provider.String
			}
			if model.Valid && model.String != "" {
				sess.Model = model.String
			}
			if mode.Valid && mode.String != "" {
				sess.Mode = mode.String
			}
			if workDir.Valid && workDir.String != "" {
				sess.WorkDir = workDir.String
			}
			sess.SessionID = ""

			go runPromptInChat(bot, chatID, sess, message, false)
		}
		rows.Close()

		if len(fired) > 2000 {
			fired = make(map[string]bool)
		}
	}
}

// ─── Bot commands registration ────────────────────────────────────────────────

func registerCommands(bot *tgbotapi.BotAPI) {
	commands := []tgbotapi.BotCommand{
		{Command: "help", Description: "Xem danh sách lệnh"},
		{Command: "status", Description: "Provider, model, chế độ và thư mục hiện tại"},
		{Command: "provider", Description: "Chọn provider — /provider claude | /provider codex"},
		{Command: "model", Description: "Chọn model qua inline keyboard"},
		{Command: "agent", Description: "Chế độ Agent: đọc/sửa file, chạy lệnh"},
		{Command: "plan", Description: "Chế độ Plan: chỉ đọc, không thực thi"},
		{Command: "pwd", Description: "Xem thư mục đang làm việc"},
		{Command: "cd", Description: "Chuyển project — /cd tentrangweb.com"},
		{Command: "reset", Description: "Bắt đầu session mới"},
		{Command: "chat", Description: "Lên lịch chat hằng ngày — /chat 5:00 Xin chào"},
	}
	if _, err := bot.Request(tgbotapi.NewSetMyCommands(commands...)); err != nil {
		log.Println("Không thể đăng ký commands:", err)
	} else {
		log.Println("✅ Commands đã đăng ký với Telegram")
	}
}

// ─── Directory change ─────────────────────────────────────────────────────────

func changeDir(bot *tgbotapi.BotAPI, chatID int64, sess *Session, dir string) {
	if !strings.HasPrefix(dir, "/") {
		dir = "/www/wwwroot/" + dir
	}

	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		send(bot, chatID, "❌ Thư mục không tồn tại: `"+escCode(dir)+"`")
		return
	}

	sess.WorkDir = dir
	sess.SessionID = ""
	saveSession(chatID, sess)
	send(bot, chatID, "✅ Đã chuyển sang: `"+escCode(dir)+"`")
}

// ─── Session management (SQLite only, no in-memory cache) ────────────────────

func getSession(chatID int64) *Session {
	sess := &Session{}
	row := db.QueryRow(
		"SELECT session_id, work_dir, model, mode, provider FROM sessions WHERE chat_id = ?", chatID)
	err := row.Scan(&sess.SessionID, &sess.WorkDir, &sess.Model, &sess.Mode, &sess.Provider)
	if err != nil {
		// No row: use defaults
		if saved := loadState(); saved != "" {
			sess.WorkDir = saved
		} else {
			sess.WorkDir = cfg.DefaultWorkDir
		}
	} else if sess.WorkDir == "" {
		if saved := loadState(); saved != "" {
			sess.WorkDir = saved
		} else {
			sess.WorkDir = cfg.DefaultWorkDir
		}
	}
	return sess
}

func saveSession(chatID int64, sess *Session) {
	db.Exec(
		`INSERT OR REPLACE INTO sessions (chat_id, session_id, work_dir, model, mode, provider)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		chatID, sess.SessionID, sess.WorkDir, sess.Model, sess.Mode, sess.Provider,
	)
}

func resetSession(chatID int64) {
	db.Exec(`DELETE FROM sessions WHERE chat_id = ?`, chatID)
}

// ─── Database ─────────────────────────────────────────────────────────────────

func initDB() {
	os.MkdirAll("data", 0755)
	var err error
	db, err = sql.Open("sqlite", "data/sessions.db")
	if err != nil {
		log.Fatal("DB open failed:", err)
	}
	db.Exec(`CREATE TABLE IF NOT EXISTS sessions (
		chat_id    INTEGER PRIMARY KEY,
		session_id TEXT,
		work_dir   TEXT,
		model      TEXT,
		mode       TEXT,
		provider   TEXT
	)`)
	// Migrations cho DB cũ
	db.Exec(`ALTER TABLE sessions ADD COLUMN model TEXT`)
	db.Exec(`ALTER TABLE sessions ADD COLUMN mode TEXT`)
	db.Exec(`ALTER TABLE sessions ADD COLUMN provider TEXT`)

	db.Exec(`CREATE TABLE IF NOT EXISTS schedules (
		id      INTEGER PRIMARY KEY AUTOINCREMENT,
		chat_id INTEGER,
		user_id INTEGER,
		hour    INTEGER,
		minute  INTEGER,
		message TEXT,
		provider TEXT,
		model    TEXT,
		mode     TEXT,
		work_dir TEXT
	)`)
	db.Exec(`ALTER TABLE schedules ADD COLUMN provider TEXT`)
	db.Exec(`ALTER TABLE schedules ADD COLUMN model TEXT`)
	db.Exec(`ALTER TABLE schedules ADD COLUMN mode TEXT`)
	db.Exec(`ALTER TABLE schedules ADD COLUMN work_dir TEXT`)
}

// ─── Telegram helpers ─────────────────────────────────────────────────────────

func editMsg(bot *tgbotapi.BotAPI, chatID int64, msgID int, text string) {
	if text == "" {
		return
	}
	edit := tgbotapi.NewEditMessageText(chatID, msgID, text)
	bot.Request(edit)
}

func editMsgMarkdown(bot *tgbotapi.BotAPI, chatID int64, msgID int, text string) {
	if text == "" {
		return
	}
	edit := tgbotapi.NewEditMessageText(chatID, msgID, safeTelegramMarkdown(text))
	edit.ParseMode = tgbotapi.ModeMarkdown
	if _, err := bot.Request(edit); err != nil {
		editMsg(bot, chatID, msgID, text)
	}
}

func send(bot *tgbotapi.BotAPI, chatID int64, text string) {
	msg := tgbotapi.NewMessage(chatID, safeTelegramMarkdown(text))
	msg.ParseMode = tgbotapi.ModeMarkdown
	if _, err := bot.Send(msg); err != nil {
		msg.ParseMode = ""
		msg.Text = text
		bot.Send(msg)
	}
}

func sendLong(bot *tgbotapi.BotAPI, chatID int64, text string) {
	const maxLen = 4000
	for len(text) > 0 {
		runes := []rune(text)
		if len(runes) <= maxLen {
			send(bot, chatID, text)
			break
		}
		sub := string(runes[:maxLen])
		cutAt := maxLen
		if idx := strings.LastIndex(sub, "\n"); idx > 100 {
			cutAt = len([]rune(sub[:idx+1]))
		}
		send(bot, chatID, string(runes[:cutAt]))
		text = string(runes[cutAt:])
	}
}

func escCode(s string) string {
	s = strings.ReplaceAll(s, "`", "'")
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return s
}

func safeTelegramMarkdown(s string) string {
	var b strings.Builder
	inCode := false
	for i := 0; i < len(s); {
		if strings.HasPrefix(s[i:], "```") {
			inCode = !inCode
			b.WriteString("```")
			i += 3
			continue
		}
		if s[i] == '`' {
			inCode = !inCode
			b.WriteByte(s[i])
			i++
			continue
		}
		if !inCode && s[i] == '_' {
			b.WriteString(`\_`)
			i++
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

// ─── Help text ────────────────────────────────────────────────────────────────

func helpText() string {
	return `*Claude / Codex Bot* 🤖

Gửi bất kỳ tin nhắn nào để AI thực thi trên VPS.

*Provider & Model:*
/provider claude — dùng Claude Code CLI
/provider codex — dùng OpenAI Codex CLI
/model — chọn model qua inline keyboard

*Chế độ:*
/agent — đọc, sửa file, chạy lệnh (mặc định)
/plan — chỉ đọc và lập kế hoạch, không thực thi

*Điều hướng:*
/pwd — xem thư mục hiện tại
/cd tên.trangweb.com — chuyển sang project khác
/reset — bắt đầu session mới
/status — xem provider, model và chế độ hiện tại

*Lên lịch chat hằng ngày:*
/chat 5:00 Xin chào — mỗi ngày 5:00 tự gửi "Xin chào"
/chat list — xem các lịch đã đặt
/chat del 1 — xóa lịch số 1
_Mẹo: đặt /chat đúng giờ muốn cửa sổ usage 5 giờ bắt đầu._

*Ví dụ:*
• _"sửa lỗi trong file index.php"_
• _"tạo trang login với form đơn giản"_
• _"kiểm tra error log của PHP"_`
}

// ─── Utilities ────────────────────────────────────────────────────────────────

func mustEnv(key string) string {
	v := os.Getenv(key)
	if v == "" {
		log.Fatalf("❌ Thiếu biến môi trường bắt buộc: %s", key)
	}
	return v
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func parseAgentTimeout() time.Duration {
	secondsText := strings.TrimSpace(getEnv("AGENT_TIMEOUT_SECONDS", "3600"))
	seconds, err := strconv.Atoi(secondsText)
	if err != nil {
		log.Printf("⚠️ AGENT_TIMEOUT_SECONDS không hợp lệ (%q), dùng mặc định 3600 giây", secondsText)
		seconds = 3600
	}
	if seconds <= 0 {
		return 0
	}
	return time.Duration(seconds) * time.Second
}

func agentCommand(name string, args ...string) (*exec.Cmd, context.Context, context.CancelFunc) {
	if cfg.AgentTimeout <= 0 {
		ctx, cancel := context.WithCancel(context.Background())
		return exec.CommandContext(ctx, name, args...), ctx, cancel
	}
	ctx, cancel := context.WithTimeout(context.Background(), cfg.AgentTimeout)
	return exec.CommandContext(ctx, name, args...), ctx, cancel
}

func parseIDs(s string) map[int64]bool {
	m := make(map[int64]bool)
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if id, err := strconv.ParseInt(part, 10, 64); err == nil {
			m[id] = true
		}
	}
	return m
}

func parseHM(s string) (h, m int, ok bool) {
	p := strings.SplitN(s, ":", 2)
	if len(p) != 2 {
		return 0, 0, false
	}
	h, err1 := strconv.Atoi(strings.TrimSpace(p[0]))
	m, err2 := strconv.Atoi(strings.TrimSpace(p[1]))
	if err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, 0, false
	}
	return h, m, true
}
