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
		if update.CallbackQuery != nil {
			go handleAICallback(bot, update.CallbackQuery)
			continue
		}

		if update.Message == nil {
			continue
		}

		if update.Message.IsCommand() {
			chatID := update.Message.Chat.ID
			switch update.Message.Command() {
			case "start":
				state := getUserState(chatID)
				modelName := getModelName(state.Model)
				msgText := fmt.Sprintf("🤖 *Welcome to the AI Assistant!*\n\nI can remember our conversation context. Just send me a message to start chatting.\n\n⚙️ *Current Model:* `%s`\n🧠 *Context Memory:* `%d/10 Messages`\n\n👇 *Select a model below or use /new to start a new chat.*", modelName, len(state.History))
				
				msg := tgbotapi.NewMessage(chatID, msgText)
				msg.ParseMode = "Markdown"
				
				keyboard := tgbotapi.NewInlineKeyboardMarkup(
					tgbotapi.NewInlineKeyboardRow(
						tgbotapi.NewInlineKeyboardButtonData("Nemotron Super (120B)", "aimodel:nvidia/nemotron-3-super-120b-a12b:free"),
					),
					tgbotapi.NewInlineKeyboardRow(
						tgbotapi.NewInlineKeyboardButtonData("Nemotron Nano (30B)", "aimodel:nvidia/nemotron-3-nano-omni-30b-a3b-reasoning:free"),
					),
					tgbotapi.NewInlineKeyboardRow(
						tgbotapi.NewInlineKeyboardButtonData("✨ New Chat (Clear Context)", "aiclear"),
					),
				)
				msg.ReplyMarkup = keyboard
				bot.Send(msg)
				
			case "model":
				sendModelSelection(bot, chatID)
			case "new", "clear":
				clearHistory(chatID)
				msg := tgbotapi.NewMessage(chatID, "✨ *New Chat Started!* Context memory cleared.")
				msg.ParseMode = "Markdown"
				bot.Send(msg)
			}
			continue
		}

		if update.Message.Text != "" {
			go handleAIMessage(bot, update.Message.Chat.ID, update.Message.Text)
		}
	}
}

func sendModelSelection(bot *tgbotapi.BotAPI, chatID int64) {
	msg := tgbotapi.NewMessage(chatID, "⚙️ *Choose your AI Model:*")
	msg.ParseMode = "Markdown"
	
	keyboard := tgbotapi.NewInlineKeyboardMarkup(
		tgbotapi.NewInlineKeyboardRow(
			tgbotapi.NewInlineKeyboardButtonData("Nemotron Super (120B)", "aimodel:nvidia/nemotron-3-super-120b-a12b:free"),
		),
		tgbotapi.NewInlineKeyboardRow(
			tgbotapi.NewInlineKeyboardButtonData("Nemotron Nano (30B)", "aimodel:nvidia/nemotron-3-nano-omni-30b-a3b-reasoning:free"),
		),
	)
	msg.ReplyMarkup = keyboard
	bot.Send(msg)
}

func handleAICallback(bot *tgbotapi.BotAPI, query *tgbotapi.CallbackQuery) {
	data := query.Data
	
	if strings.HasPrefix(data, "aimodel:") {
		modelID := strings.TrimPrefix(data, "aimodel:")
		setModel(query.Message.Chat.ID, modelID)
		bot.Request(tgbotapi.NewCallback(query.ID, "Model switched!"))

		state := getUserState(query.Message.Chat.ID)
		modelName := getModelName(modelID)
		
		// If the original message was the /start message, update it in-place
		if strings.Contains(query.Message.Text, "Welcome to the AI Assistant") {
			msgText := fmt.Sprintf("🤖 *Welcome to the AI Assistant!*\n\nI can remember our conversation context. Just send me a message to start chatting.\n\n⚙️ *Current Model:* `%s`\n🧠 *Context Memory:* `%d/10 Messages`\n\n👇 *Select a model below or use /new to start a new chat.*", modelName, len(state.History))
			editMsg := tgbotapi.NewEditMessageText(query.Message.Chat.ID, query.Message.MessageID, msgText)
			editMsg.ParseMode = "Markdown"
			editMsg.ReplyMarkup = query.Message.ReplyMarkup
			bot.Send(editMsg)
		} else {
			// Otherwise just replace the "Choose your AI model" message
			msg := tgbotapi.NewEditMessageText(query.Message.Chat.ID, query.Message.MessageID, fmt.Sprintf("✅ *Model Switched*\n\nYou are now chatting with: `%s`", modelName))
			msg.ParseMode = "Markdown"
			bot.Send(msg)
		}
		
	} else if data == "aiclear" {
		clearHistory(query.Message.Chat.ID)
		bot.Request(tgbotapi.NewCallback(query.ID, "New Chat Started"))
		msg := tgbotapi.NewMessage(query.Message.Chat.ID, "✨ *New Chat Started!* Context memory cleared.")
		msg.ParseMode = "Markdown"
		bot.Send(msg)
	} else if data == "aisettings" {
		bot.Request(tgbotapi.NewCallback(query.ID, "Settings"))
		sendModelSelection(bot, query.Message.Chat.ID)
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

	state = getUserState(chatID) // Fetch state again to get updated history length
	mdResponse := fmt.Sprintf("%s\n\n---\n🤖 *Model:* `%s`\n🧠 *Context:* `%d/10 Messages`", replyText, modelName, len(state.History))

	msg := tgbotapi.NewMessage(chatID, mdResponse)
	msg.ParseMode = "Markdown"

	keyboard := tgbotapi.NewInlineKeyboardMarkup(
		tgbotapi.NewInlineKeyboardRow(
			tgbotapi.NewInlineKeyboardButtonData("✨ New Chat", "aiclear"),
			tgbotapi.NewInlineKeyboardButtonData("⚙️ Switch Model", "aisettings"),
		),
	)
	msg.ReplyMarkup = keyboard

	_, err = bot.Send(msg)
	if err != nil {
		// Fallback to plain text if Markdown parsing fails due to unclosed tags
		msg.Text = replyText + fmt.Sprintf("\n\n--- Model: %s | Context: %d/10", modelName, len(state.History))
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
