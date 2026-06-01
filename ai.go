package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

type AIState struct {
	Model   string
	History []Message
}

var userStates = struct {
	sync.RWMutex
	m map[int64]*AIState
}{m: make(map[int64]*AIState)}

func getUserState(chatID int64) *AIState {
	userStates.Lock()
	defer userStates.Unlock()
	state, ok := userStates.m[chatID]
	if !ok {
		state = &AIState{
			Model:   "nvidia/nemotron-3-super-120b-a12b:free",
			History: make([]Message, 0),
		}
		userStates.m[chatID] = state
	}
	return state
}

func addMessageToHistory(chatID int64, msg Message) {
	state := getUserState(chatID)
	userStates.Lock()
	defer userStates.Unlock()
	
	state.History = append(state.History, msg)
	if len(state.History) > 10 { // Keep last 10 messages for context
		state.History = state.History[1:]
	}
}

func clearHistory(chatID int64) {
	state := getUserState(chatID)
	userStates.Lock()
	defer userStates.Unlock()
	state.History = make([]Message, 0)
}

func setModel(chatID int64, model string) {
	state := getUserState(chatID)
	userStates.Lock()
	defer userStates.Unlock()
	state.Model = model
}

func getModelName(modelID string) string {
	switch modelID {
	case "nvidia/nemotron-3-super-120b-a12b:free":
		return "Nemotron Super (120B)"
	case "nvidia/nemotron-3-nano-omni-30b-a3b-reasoning:free":
		return "Nemotron Nano (30B)"
	default:
		return modelID
	}
}

type OpenRouterRequest struct {
	Model    string    `json:"model"`
	Messages []Message `json:"messages"`
}

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type OpenRouterResponse struct {
	Choices []struct {
		Message Message `json:"message"`
	} `json:"choices"`
}

func RunAIBotHandler(bot *tgbotapi.BotAPI, updates tgbotapi.UpdatesChannel) {
	for update := range updates {
		var chatID int64
		if update.Message != nil {
			chatID = update.Message.Chat.ID
		} else if update.CallbackQuery != nil {
			chatID = update.CallbackQuery.Message.Chat.ID
		} else {
			continue
		}

		if !isAuthenticated(chatID) {
			if update.Message != nil {
				if update.Message.Text == getBotPassword() {
					authenticateUser(chatID)
					msg := tgbotapi.NewMessage(chatID, "✅ *Password accepted!*\n\nWelcome to OpenRouter AI Bot. Send `/start` to open the Dashboard.")
					msg.ParseMode = "Markdown"
					bot.Send(msg)
				} else {
					msg := tgbotapi.NewMessage(chatID, "🔒 *Authentication Required*\n\nPlease enter the correct password to use this bot.")
					msg.ParseMode = "Markdown"
					bot.Send(msg)
				}
			} else if update.CallbackQuery != nil {
				bot.Request(tgbotapi.NewCallback(update.CallbackQuery.ID, "🔒 Authentication Required"))
			}
			continue
		}

		if update.CallbackQuery != nil {
			go handleAICallback(bot, update.CallbackQuery)
			continue
		}

		if update.Message == nil {
			continue
		}

		if update.Message.IsCommand() {
			if update.Message.Command() == "start" {
				sendMainMenu(bot, update.Message.Chat.ID, 0)
			}
			continue
		}

		if update.Message.Text != "" {
			go handleAIMessage(bot, update.Message.Chat.ID, update.Message.Text)
		}
	}
}

func sendMainMenu(bot *tgbotapi.BotAPI, chatID int64, messageID int) {
	state := getUserState(chatID)
	modelName := getModelName(state.Model)
	
	msgText := fmt.Sprintf(`🤖 <b>OpenRouter AI Dashboard</b>
━━━━━━━━━━━━━━━
⚙️ <b>Current Model:</b> <code>%s</code>

<i>Select an action below to manage your bot:</i>`, modelName)

	keyboard := tgbotapi.NewInlineKeyboardMarkup(
		tgbotapi.NewInlineKeyboardRow(
			tgbotapi.NewInlineKeyboardButtonData("🤖 Switch AI Model", "aimenu:models"),
		),
		tgbotapi.NewInlineKeyboardRow(
			tgbotapi.NewInlineKeyboardButtonData("✨ New Chat (Clear Memory)", "aiclear"),
		),
		tgbotapi.NewInlineKeyboardRow(
			tgbotapi.NewInlineKeyboardButtonData("❌ Close Menu", "aimenu:close"),
		),
	)

	if messageID == 0 {
		msg := tgbotapi.NewMessage(chatID, msgText)
		msg.ParseMode = "HTML"
		msg.ReplyMarkup = keyboard
		bot.Send(msg)
	} else {
		editMsg := tgbotapi.NewEditMessageText(chatID, messageID, msgText)
		editMsg.ParseMode = "HTML"
		editMsg.ReplyMarkup = &keyboard
		bot.Send(editMsg)
	}
}

func sendModelMenu(bot *tgbotapi.BotAPI, chatID int64, messageID int) {
	state := getUserState(chatID)
	
	msgText := "⚙️ <b>Select your preferred AI Model:</b>"
	
	// Add a ✅ next to the active model
	superText := "Nemotron Super (120B)"
	if state.Model == "nvidia/nemotron-3-super-120b-a12b:free" {
		superText = "✅ " + superText
	}
	
	nanoText := "Nemotron Nano (30B)"
	if state.Model == "nvidia/nemotron-3-nano-omni-30b-a3b-reasoning:free" {
		nanoText = "✅ " + nanoText
	}

	keyboard := tgbotapi.NewInlineKeyboardMarkup(
		tgbotapi.NewInlineKeyboardRow(
			tgbotapi.NewInlineKeyboardButtonData(superText, "aimodel:nvidia/nemotron-3-super-120b-a12b:free"),
		),
		tgbotapi.NewInlineKeyboardRow(
			tgbotapi.NewInlineKeyboardButtonData(nanoText, "aimodel:nvidia/nemotron-3-nano-omni-30b-a3b-reasoning:free"),
		),
		tgbotapi.NewInlineKeyboardRow(
			tgbotapi.NewInlineKeyboardButtonData("🔙 Back to Dashboard", "aimenu:main"),
		),
	)

	editMsg := tgbotapi.NewEditMessageText(chatID, messageID, msgText)
	editMsg.ParseMode = "HTML"
	editMsg.ReplyMarkup = &keyboard
	bot.Send(editMsg)
}

func handleAICallback(bot *tgbotapi.BotAPI, query *tgbotapi.CallbackQuery) {
	data := query.Data
	chatID := query.Message.Chat.ID
	messageID := query.Message.MessageID

	if data == "aimenu:main" {
		bot.Request(tgbotapi.NewCallback(query.ID, ""))
		sendMainMenu(bot, chatID, messageID)
	} else if data == "aimenu:models" {
		bot.Request(tgbotapi.NewCallback(query.ID, ""))
		sendModelMenu(bot, chatID, messageID)
	} else if data == "aimenu:close" {
		bot.Request(tgbotapi.NewCallback(query.ID, "Menu closed"))
		// Delete the menu message
		deleteMsg := tgbotapi.NewDeleteMessage(chatID, messageID)
		bot.Send(deleteMsg)
	} else if data == "aimenu:open_new" {
		bot.Request(tgbotapi.NewCallback(query.ID, "Opening Dashboard..."))
		sendMainMenu(bot, chatID, 0) // send as new message
	} else if strings.HasPrefix(data, "aimodel:") {
		modelID := strings.TrimPrefix(data, "aimodel:")
		setModel(chatID, modelID)
		
		bot.Request(tgbotapi.NewCallback(query.ID, "✅ Model switched successfully!"))
		sendMainMenu(bot, chatID, messageID) // Return to main menu
		
	} else if data == "aiclear" {
		clearHistory(chatID)
		bot.Request(tgbotapi.NewCallback(query.ID, "✨ Context memory cleared!"))
		sendMainMenu(bot, chatID, messageID) // Update main menu to reflect 0/10 memory
	}
}

func handleAIMessage(bot *tgbotapi.BotAPI, chatID int64, text string) {
	bot.Send(tgbotapi.NewChatAction(chatID, tgbotapi.ChatTyping))

	addMessageToHistory(chatID, Message{Role: "user", Content: text})

	state := getUserState(chatID)
	modelID := state.Model
	modelName := getModelName(modelID)
	
	replyText, err := getAIResponse(state.History, modelID)
	if err != nil {
		replyText = fmt.Sprintf("❌ *Error:* `%v`", err)
	} else {
		addMessageToHistory(chatID, Message{Role: "assistant", Content: replyText})
	}

	mdResponse := fmt.Sprintf("%s\n\n---\n🤖 *Model:* `%s`", replyText, modelName)

	msg := tgbotapi.NewMessage(chatID, mdResponse)
	msg.ParseMode = "Markdown"

	// Only 1 inline button to open the dashboard cleanly
	keyboard := tgbotapi.NewInlineKeyboardMarkup(
		tgbotapi.NewInlineKeyboardRow(
			tgbotapi.NewInlineKeyboardButtonData("⚙️ Open Bot Menu", "aimenu:open_new"),
		),
	)
	msg.ReplyMarkup = keyboard

	_, err = bot.Send(msg)
	if err != nil {
		// Fallback to plain text if Markdown fails
		msg.Text = replyText + fmt.Sprintf("\n\n--- Model: %s", modelName)
		msg.ParseMode = ""
		bot.Send(msg)
	}
}

func getAIResponse(messages []Message, model string) (string, error) {
	apiKey := os.Getenv("OPENROUTER_API_KEY")
	if apiKey == "" {
		return "", fmt.Errorf("OPENROUTER_API_KEY is not set")
	}

	url := "https://openrouter.ai/api/v1/chat/completions"

	reqBody := OpenRouterRequest{
		Model:    model,
		Messages: messages,
	}

	jsonBody, _ := json.Marshal(reqBody)

	req, _ := http.NewRequest("POST", url, bytes.NewBuffer(jsonBody))
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("HTTP-Referer", "https://github.com")
	req.Header.Set("X-Title", "Telegram AI Bot")

	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("API returned status %d", resp.StatusCode)
	}

	var orResp OpenRouterResponse
	body, _ := io.ReadAll(resp.Body)
	json.Unmarshal(body, &orResp)

	if len(orResp.Choices) > 0 {
		return orResp.Choices[0].Message.Content, nil
	}

	return "", fmt.Errorf("no response from AI")
}
