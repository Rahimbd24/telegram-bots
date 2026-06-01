package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

type CoinPaprikaSearch struct {
	Currencies []struct {
		Id     string `json:"id"`
		Name   string `json:"name"`
		Symbol string `json:"symbol"`
	} `json:"currencies"`
}

type CoinPaprikaTicker struct {
	Id     string `json:"id"`
	Name   string `json:"name"`
	Symbol string `json:"symbol"`
	Quotes struct {
		USD struct {
			Price            float64 `json:"price"`
			PercentChange24h float64 `json:"percent_change_24h"`
		} `json:"USD"`
	} `json:"quotes"`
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
		
		// Acknowledge the callback immediately
		bot.Request(tgbotapi.NewCallback(query.ID, "Refreshing data..."))
		
		ticker, err := fetchCoinDataByID(coinId)
		if err != nil {
			return 
		}

		text := formatCryptoMessage(ticker)
		
		editMsg := tgbotapi.NewEditMessageText(query.Message.Chat.ID, query.Message.MessageID, text)
		editMsg.ParseMode = "HTML"
		
		keyboard := tgbotapi.NewInlineKeyboardMarkup(
			tgbotapi.NewInlineKeyboardRow(
				tgbotapi.NewInlineKeyboardButtonData("🔄 Refresh", "refresh_crypto:"+ticker.Id),
			),
		)
		editMsg.ReplyMarkup = &keyboard
		
		bot.Send(editMsg)
	}
}

func handleCryptoMessage(bot *tgbotapi.BotAPI, chatID int64, query string) {
	ticker, err := searchCoinData(query)
	if err != nil {
		text := fmt.Sprintf("❌ <b>Not Found:</b> Sorry, I couldn't find any cryptocurrency matching <code>%s</code>. Please check the spelling.", query)
		msg := tgbotapi.NewMessage(chatID, text)
		msg.ParseMode = "HTML"
		bot.Send(msg)
		return
	}

	text := formatCryptoMessage(ticker)
	msg := tgbotapi.NewMessage(chatID, text)
	msg.ParseMode = "HTML"

	// Add Refresh Button
	keyboard := tgbotapi.NewInlineKeyboardMarkup(
		tgbotapi.NewInlineKeyboardRow(
			tgbotapi.NewInlineKeyboardButtonData("🔄 Refresh", "refresh_crypto:"+ticker.Id),
		),
	)
	msg.ReplyMarkup = keyboard

	bot.Send(msg)
}

func searchCoinData(query string) (*CoinPaprikaTicker, error) {
	query = strings.ToLower(strings.TrimSpace(query))
	safeQuery := url.QueryEscape(query)
	
	// 1. Search to get the exact ID
	searchURL := fmt.Sprintf("https://api.coinpaprika.com/v1/search?q=%s&c=currencies&limit=1", safeQuery)
	resp, err := http.Get(searchURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("search API error: %d", resp.StatusCode)
	}

	body, _ := io.ReadAll(resp.Body)
	var searchData CoinPaprikaSearch
	if err := json.Unmarshal(body, &searchData); err != nil {
		return nil, err
	}

	if len(searchData.Currencies) == 0 {
		return nil, fmt.Errorf("not found")
	}

	coinId := searchData.Currencies[0].Id

	// 2. Fetch ticker using the ID
	return fetchCoinDataByID(coinId)
}

func fetchCoinDataByID(id string) (*CoinPaprikaTicker, error) {
	apiURL := fmt.Sprintf("https://api.coinpaprika.com/v1/tickers/%s", id)
	
	resp, err := http.Get(apiURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ticker API error: %d", resp.StatusCode)
	}

	body, _ := io.ReadAll(resp.Body)
	var ticker CoinPaprikaTicker
	if err := json.Unmarshal(body, &ticker); err != nil {
		return nil, err
	}

	return &ticker, nil
}

func formatCryptoMessage(ticker *CoinPaprikaTicker) string {
	price := ticker.Quotes.USD.Price
	change := ticker.Quotes.USD.PercentChange24h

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

⏱ <i>Last Updated: %s</i>`, ticker.Name, ticker.Symbol, priceStr, trendIcon, changeStr, currentTime)

	return text
}
