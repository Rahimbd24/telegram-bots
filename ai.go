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

var userModels = struct {
	sync.RWMutex
	m map[int64]string
}{m: make(map[int64]string)}

func setUserModel(chatID int64, model string) {
	userModels.Lock()
	defer userModels.Unlock()
	userModels.m[chatID] = model
}

func getUserModel(chatID int64) string {
	userModels.RLock()
	defer userModels.RUnlock()
	model, ok := userModels.m[chatID]
	if !ok {
		return "nvidia/nemotron-3-super-120b-a12b:free" // Default model
	}
	return model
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
		// Handle inline keyboard button callbacks
		if update.CallbackQuery != nil {
			go handleCallbackQuery(bot, update.CallbackQuery)
			continue
		}

		if update.Message == nil {
			continue
		}

		if update.Message.IsCommand() {
			switch update.Message.Command() {
			case "start":
				msg := tgbotapi.NewMessage(update.Message.Chat.ID, "👋 <b>Welcome to OpenRouter AI Bot!</b>\n\nAsk me any question and I will assist you.\n\n⚙️ <i>Use /model to switch between different AI models at any time.</i>")
				msg.ParseMode = "HTML"
				bot.Send(msg)
			case "model":
				msg := tgbotapi.NewMessage(update.Message.Chat.ID, "🤖 <b>Select an AI model to chat with:</b>")
				msg.ParseMode = "HTML"
				
				keyboard := tgbotapi.NewInlineKeyboardMarkup(
					tgbotapi.NewInlineKeyboardRow(
						tgbotapi.NewInlineKeyboardButtonData("Nemotron Super (120B)", "model:nvidia/nemotron-3-super-120b-a12b:free"),
					),
					tgbotapi.NewInlineKeyboardRow(
						tgbotapi.NewInlineKeyboardButtonData("Nemotron Nano (30B)", "model:nvidia/nemotron-3-nano-omni-30b-a3b-reasoning:free"),
					),
				)
				msg.ReplyMarkup = keyboard
				bot.Send(msg)
			}
			continue
		}

		if update.Message.Text != "" {
			go handleAIMessage(bot, update.Message.Chat.ID, update.Message.Text)
		}
	}
}

func handleCallbackQuery(bot *tgbotapi.BotAPI, query *tgbotapi.CallbackQuery) {
	data := query.Data
	if strings.HasPrefix(data, "model:") {
		modelID := strings.TrimPrefix(data, "model:")
		setUserModel(query.Message.Chat.ID, modelID)
		
		callback := tgbotapi.NewCallback(query.ID, "Model switched")
		bot.Request(callback)

		modelName := getModelName(modelID)
		msg := tgbotapi.NewMessage(query.Message.Chat.ID, fmt.Sprintf("✅ <b>Model successfully switched!</b>\n\nYou are now chatting with: <code>%s</code>", modelName))
		msg.ParseMode = "HTML"
		bot.Send(msg)
	}
}

func handleAIMessage(bot *tgbotapi.BotAPI, chatID int64, text string) {
	// Let the user know the bot is typing
	bot.Send(tgbotapi.NewChatAction(chatID, tgbotapi.ChatTyping))

	modelID := getUserModel(chatID)
	modelName := getModelName(modelID)
	
	replyText, err := getAIResponse(text, modelID)
	if err != nil {
		replyText = fmt.Sprintf("❌ <b>Sorry, I encountered an error:</b>\n<code>%v</code>", err)
	}

	// Format response beautifully
	formattedResponse := fmt.Sprintf("%s\n\n━━━━━━━━━━━━━━━\n🤖 <b>Model:</b> <code>%s</code>\n⚙️ <i>Powered by OpenRouter</i>", replyText, modelName)

	msg := tgbotapi.NewMessage(chatID, formattedResponse)
	msg.ParseMode = "HTML"
	bot.Send(msg)
}

func getAIResponse(prompt string, model string) (string, error) {
	apiKey := os.Getenv("OPENROUTER_API_KEY")
	if apiKey == "" {
		return "", fmt.Errorf("OPENROUTER_API_KEY is not set")
	}

	reply, err := callOpenRouter(prompt, model, apiKey)
	if err == nil && reply != "" {
		// Escape HTML tags to prevent parsing errors in Telegram HTML mode
		reply = strings.ReplaceAll(reply, "<", "&lt;")
		reply = strings.ReplaceAll(reply, ">", "&gt;")
		return reply, nil
	}

	return "", fmt.Errorf("API request failed: %v", err)
}

func callOpenRouter(prompt, model, apiKey string) (string, error) {
	url := "https://openrouter.ai/api/v1/chat/completions"

	reqBody := OpenRouterRequest{
		Model: model,
		Messages: []Message{
			{Role: "user", Content: prompt},
		},
	}

	jsonBody, err := json.Marshal(reqBody)
	if err != nil {
		return "", err
	}

	req, err := http.NewRequest("POST", url, bytes.NewBuffer(jsonBody))
	if err != nil {
		return "", err
	}

	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("HTTP-Referer", "https://github.com")
	req.Header.Set("X-Title", "Telegram Bot")

	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("API returned status %d: %s", resp.StatusCode, string(body))
	}

	var orResp OpenRouterResponse
	body, _ := io.ReadAll(resp.Body)
	if err := json.Unmarshal(body, &orResp); err != nil {
		return "", err
	}

	if len(orResp.Choices) > 0 {
		return orResp.Choices[0].Message.Content, nil
	}

	return "", fmt.Errorf("no choices returned from API")
}
