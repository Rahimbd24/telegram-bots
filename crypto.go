package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

type CoinCapResponse struct {
	Data []CoinCapAsset `json:"data"`
}

type CoinCapAsset struct {
	Id                string `json:"id"`
	Symbol            string `json:"symbol"`
	Name              string `json:"name"`
	PriceUsd          string `json:"priceUsd"`
	ChangePercent24Hr string `json:"changePercent24Hr"`
}

func RunCryptoBotHandler(bot *tgbotapi.BotAPI, updates tgbotapi.UpdatesChannel) {
	for update := range updates {
		if update.CallbackQuery != nil {
			go handleCryptoCallback(bot, update.CallbackQuery)
			continue
		}

		if update.Message == nil {
			continue
		}

		if update.Message.IsCommand() && update.Message.Command() == "start" {
			msg := tgbotapi.NewMessage(update.Message.Chat.ID, "👋 <b>Welcome to the Professional Crypto Price Bot!</b>\n\nSend me any cryptocurrency name or ticker (e.g., <code>BTC</code>, <code>Bitcoin</code>, <code>/eth</code>, <code>doge</code>) to get its real-time price.")
			msg.ParseMode = "HTML"
			bot.Send(msg)
			continue
		}

		if update.Message.Text != "" {
			query := strings.TrimSpace(update.Message.Text)
			query = strings.TrimPrefix(query, "/") // Handle /btc, /bitcoin
			if query != "" {
				go handleCryptoMessage(bot, update.Message.Chat.ID, query)
			}
		}
	}
}

func handleCryptoCallback(bot *tgbotapi.BotAPI, query *tgbotapi.CallbackQuery) {
	data := query.Data
	if strings.HasPrefix(data, "refresh_crypto:") {
		coinId := strings.TrimPrefix(data, "refresh_crypto:")
		
		// Acknowledge the callback immediately to remove loading state from UI
		bot.Request(tgbotapi.NewCallback(query.ID, "Refreshing data..."))
		
		asset, err := fetchCoinDataByID(coinId) // Fetch by exact ID for refresh
		if err != nil {
			return 
		}

		text := formatCryptoMessage(asset)
		
		editMsg := tgbotapi.NewEditMessageText(query.Message.Chat.ID, query.Message.MessageID, text)
		editMsg.ParseMode = "HTML"
		
		keyboard := tgbotapi.NewInlineKeyboardMarkup(
			tgbotapi.NewInlineKeyboardRow(
				tgbotapi.NewInlineKeyboardButtonData("🔄 Refresh", "refresh_crypto:"+asset.Id),
			),
		)
		editMsg.ReplyMarkup = &keyboard
		
		bot.Send(editMsg)
	}
}

func handleCryptoMessage(bot *tgbotapi.BotAPI, chatID int64, query string) {
	asset, err := searchCoinData(query)
	if err != nil {
		text := fmt.Sprintf("❌ <b>Not Found:</b> Sorry, I couldn't find any cryptocurrency matching <code>%s</code>. Please check the spelling.", query)
		msg := tgbotapi.NewMessage(chatID, text)
		msg.ParseMode = "HTML"
		bot.Send(msg)
		return
	}

	text := formatCryptoMessage(asset)
	msg := tgbotapi.NewMessage(chatID, text)
	msg.ParseMode = "HTML"

	// Add Refresh Button
	keyboard := tgbotapi.NewInlineKeyboardMarkup(
		tgbotapi.NewInlineKeyboardRow(
			tgbotapi.NewInlineKeyboardButtonData("🔄 Refresh", "refresh_crypto:"+asset.Id),
		),
	)
	msg.ReplyMarkup = keyboard

	bot.Send(msg)
}

func searchCoinData(query string) (*CoinCapAsset, error) {
	query = strings.ToLower(strings.TrimSpace(query))
	safeQuery := url.QueryEscape(query)
	// For search, we use the assets endpoint
	apiURL := fmt.Sprintf("https://api.coincap.io/v2/assets?search=%s&limit=1", safeQuery)
	
	resp, err := http.Get(apiURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("API error: %d", resp.StatusCode)
	}

	body, _ := io.ReadAll(resp.Body)
	var data CoinCapResponse
	if err := json.Unmarshal(body, &data); err != nil {
		return nil, err
	}

	if len(data.Data) == 0 {
		return nil, fmt.Errorf("not found")
	}

	return &data.Data[0], nil
}

func fetchCoinDataByID(id string) (*CoinCapAsset, error) {
	// For refresh, we use the exact ID to ensure we don't do a fuzzy search again
	apiURL := fmt.Sprintf("https://api.coincap.io/v2/assets/%s", id)
	
	resp, err := http.Get(apiURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("API error: %d", resp.StatusCode)
	}

	body, _ := io.ReadAll(resp.Body)
	var data struct {
		Data CoinCapAsset `json:"data"`
	}
	if err := json.Unmarshal(body, &data); err != nil {
		return nil, err
	}

	return &data.Data, nil
}

func formatCryptoMessage(asset *CoinCapAsset) string {
	price, _ := strconv.ParseFloat(asset.PriceUsd, 64)
	change, _ := strconv.ParseFloat(asset.ChangePercent24Hr, 64)

	var priceStr string
	if price < 0.01 {
		priceStr = fmt.Sprintf("$%.6f", price) // Show more decimals for cheap coins
	} else if price < 1.0 {
		priceStr = fmt.Sprintf("$%.4f", price)
	} else {
		priceStr = fmt.Sprintf("$%.2f", price)
	}

	var changeStr string
	var trendIcon string
	if change >= 0 {
		changeStr = fmt.Sprintf("+%.2f%%", change)
		trendIcon = "🟢"
	} else {
		changeStr = fmt.Sprintf("%.2f%%", change)
		trendIcon = "🔴"
	}

	// BD Timezone (+6)
	loc := time.FixedZone("BDT", 6*60*60)
	currentTime := time.Now().In(loc).Format("02 Jan 2006, 03:04:05 PM")

	text := fmt.Sprintf(`🌟 <b>%s (%s)</b> 🌟
━━━━━━━━━━━━━━━
💰 <b>Price:</b> <code>%s</code>
%s <b>24h Change:</b> <code>%s</code>

⏱ <i>Last Updated: %s</i>`, asset.Name, asset.Symbol, priceStr, trendIcon, changeStr, currentTime)

	return text
}
