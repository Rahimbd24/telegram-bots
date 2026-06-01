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

type CryptoCompareResponse struct {
	USD float64 `json:"USD"`
}

type CoinGeckoResponse map[string]struct {
	USD float64 `json:"usd"`
}

type CoinPaprikaSearch struct {
	Currencies []struct {
		Name   string `json:"name"`
		Symbol string `json:"symbol"`
	} `json:"currencies"`
}

type CryptoAsset struct {
	Symbol   string
	Name     string
	PriceUsd float64
	Provider string
}

func RunCryptoBotHandler(bot *tgbotapi.BotAPI, updates tgbotapi.UpdatesChannel) {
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
					msg := tgbotapi.NewMessage(chatID, "✅ <b>Password accepted!</b>\n\nWelcome to Crypto Bot. Send <code>/start</code> to begin.")
					msg.ParseMode = "HTML"
					bot.Send(msg)
				} else {
					msg := tgbotapi.NewMessage(chatID, "🔒 <b>Authentication Required</b>\n\nPlease enter the correct password to use this bot.")
					msg.ParseMode = "HTML"
					bot.Send(msg)
				}
			} else if update.CallbackQuery != nil {
				bot.Request(tgbotapi.NewCallback(update.CallbackQuery.ID, "🔒 Authentication Required"))
			}
			continue
		}

		if update.CallbackQuery != nil {
			go handleCryptoCallback(bot, update.CallbackQuery)
			continue
		}

		if update.Message == nil {
			continue
		}

		if update.Message.IsCommand() && update.Message.Command() == "start" {
			msg := tgbotapi.NewMessage(update.Message.Chat.ID, "👋 <b>Welcome to the Real-Time Crypto Price Bot!</b>\n\nSend me any cryptocurrency name or ticker (e.g., <code>BTC</code>, <code>Bitcoin</code>, <code>/eth</code>, <code>doge</code>) to get its real-time price.")
			msg.ParseMode = "HTML"
			bot.Send(msg)
			continue
		}

		if update.Message.Text != "" {
			query := strings.TrimSpace(update.Message.Text)
			query = strings.TrimPrefix(query, "/")
			if query != "" {
				go handleCryptoMessage(bot, update.Message.Chat.ID, query)
			}
		}
	}
}

func handleCryptoCallback(bot *tgbotapi.BotAPI, query *tgbotapi.CallbackQuery) {
	data := query.Data
	if strings.HasPrefix(data, "rc:") {
		parts := strings.Split(data, ":")
		if len(parts) >= 4 {
			symbol := parts[1]
			name := parts[2]
			provider := parts[3]

			bot.Request(tgbotapi.NewCallback(query.ID, "Fetching real-time price..."))
			
			// Direct fetch skips the search/resolution latency
			asset, err := fetchCryptoDirect(symbol, name, provider)
			if err != nil {
				return 
			}

			text := formatCryptoMessage(asset)
			editMsg := tgbotapi.NewEditMessageText(query.Message.Chat.ID, query.Message.MessageID, text)
			editMsg.ParseMode = "HTML"
			
			keyboard := tgbotapi.NewInlineKeyboardMarkup(
				tgbotapi.NewInlineKeyboardRow(
					tgbotapi.NewInlineKeyboardButtonData("🔄 Refresh Real-Time", data),
				),
			)
			editMsg.ReplyMarkup = &keyboard
			bot.Send(editMsg)
		}
	}
}

func handleCryptoMessage(bot *tgbotapi.BotAPI, chatID int64, query string) {
	asset, err := fetchCryptoRealTime(query)
	if err != nil {
		text := fmt.Sprintf("❌ <b>Not Found:</b> Sorry, I couldn't fetch real-time price for <code>%s</code>. Please check the spelling.", query)
		msg := tgbotapi.NewMessage(chatID, text)
		msg.ParseMode = "HTML"
		bot.Send(msg)
		return
	}

	text := formatCryptoMessage(asset)
	msg := tgbotapi.NewMessage(chatID, text)
	msg.ParseMode = "HTML"

	callbackData := fmt.Sprintf("rc:%s:%s:%s", asset.Symbol, asset.Name, asset.Provider)
	if len(callbackData) > 64 {
		callbackData = callbackData[:64] // Safe limit
	}

	keyboard := tgbotapi.NewInlineKeyboardMarkup(
		tgbotapi.NewInlineKeyboardRow(
			tgbotapi.NewInlineKeyboardButtonData("🔄 Refresh Real-Time", callbackData), 
		),
	)
	msg.ReplyMarkup = keyboard

	bot.Send(msg)
}

func fetchCryptoDirect(symbol, name, provider string) (*CryptoAsset, error) {
	if provider == "CryptoCompare" {
		ccUrl := fmt.Sprintf("https://min-api.cryptocompare.com/data/price?fsym=%s&tsyms=USD", symbol)
		resp, err := http.Get(ccUrl)
		if err == nil {
			defer resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				body, _ := io.ReadAll(resp.Body)
				var ccData CryptoCompareResponse
				if err := json.Unmarshal(body, &ccData); err == nil && ccData.USD > 0 {
					return &CryptoAsset{Symbol: symbol, Name: name, PriceUsd: ccData.USD, Provider: "CryptoCompare"}, nil
				}
			}
		}
	} else if provider == "CoinGecko" {
		cgId := strings.ToLower(strings.ReplaceAll(name, " ", "-"))
		cgUrl := fmt.Sprintf("https://api.coingecko.com/api/v3/simple/price?ids=%s&vs_currencies=usd", cgId)
		cgResp, err := http.Get(cgUrl)
		if err == nil {
			defer cgResp.Body.Close()
			if cgResp.StatusCode == http.StatusOK {
				body, _ := io.ReadAll(cgResp.Body)
				var cgData CoinGeckoResponse
				if err := json.Unmarshal(body, &cgData); err == nil {
					if priceData, ok := cgData[cgId]; ok && priceData.USD > 0 {
						return &CryptoAsset{Symbol: symbol, Name: name, PriceUsd: priceData.USD, Provider: "CoinGecko"}, nil
					}
				}
			}
		}
	}
	return nil, fmt.Errorf("direct fetch failed")
}

func fetchCryptoRealTime(query string) (*CryptoAsset, error) {
	// 1. Resolve Symbol and Name
	symbol, name, err := resolveCrypto(query)
	if err != nil {
		return nil, err
	}

	// 2. Try CryptoCompare (Primary)
	ccUrl := fmt.Sprintf("https://min-api.cryptocompare.com/data/price?fsym=%s&tsyms=USD", symbol)
	resp, err := http.Get(ccUrl)
	if err == nil {
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			body, _ := io.ReadAll(resp.Body)
			var ccData CryptoCompareResponse
			if err := json.Unmarshal(body, &ccData); err == nil && ccData.USD > 0 {
				return &CryptoAsset{
					Symbol:   symbol,
					Name:     name,
					PriceUsd: ccData.USD,
					Provider: "CryptoCompare",
				}, nil
			}
		}
	}

	// 3. Fallback to CoinGecko
	cgId := strings.ToLower(strings.ReplaceAll(name, " ", "-"))
	cgUrl := fmt.Sprintf("https://api.coingecko.com/api/v3/simple/price?ids=%s&vs_currencies=usd", cgId)
	cgResp, err := http.Get(cgUrl)
	if err == nil {
		defer cgResp.Body.Close()
		if cgResp.StatusCode == http.StatusOK {
			body, _ := io.ReadAll(cgResp.Body)
			var cgData CoinGeckoResponse
			if err := json.Unmarshal(body, &cgData); err == nil {
				if priceData, ok := cgData[cgId]; ok && priceData.USD > 0 {
					return &CryptoAsset{
						Symbol:   symbol,
						Name:     name,
						PriceUsd: priceData.USD,
						Provider: "CoinGecko",
					}, nil
				}
			}
		}
	}

	return nil, fmt.Errorf("failed to fetch from both Primary and Fallback APIs")
}

var popularCoins = map[string]struct{ Symbol, Name string }{
	"btc": {"BTC", "Bitcoin"}, "bitcoin": {"BTC", "Bitcoin"},
	"eth": {"ETH", "Ethereum"}, "ethereum": {"ETH", "Ethereum"},
	"usdt": {"USDT", "Tether"}, "tether": {"USDT", "Tether"},
	"bnb": {"BNB", "BNB"},
	"sol": {"SOL", "Solana"}, "solana": {"SOL", "Solana"},
	"xrp": {"XRP", "XRP"}, "ripple": {"XRP", "XRP"},
	"usdc": {"USDC", "USDC"},
	"ada": {"ADA", "Cardano"}, "cardano": {"ADA", "Cardano"},
	"doge": {"DOGE", "Dogecoin"}, "dogecoin": {"DOGE", "Dogecoin"},
	"shib": {"SHIB", "Shiba Inu"}, "shiba inu": {"SHIB", "Shiba Inu"},
	"trx": {"TRX", "TRON"}, "tron": {"TRX", "TRON"},
	"dot": {"DOT", "Polkadot"}, "polkadot": {"DOT", "Polkadot"},
	"link": {"LINK", "Chainlink"}, "chainlink": {"LINK", "Chainlink"},
	"matic": {"MATIC", "Polygon"}, "polygon": {"MATIC", "Polygon"},
	"ltc": {"LTC", "Litecoin"}, "litecoin": {"LTC", "Litecoin"},
	"bch": {"BCH", "Bitcoin Cash"}, "bitcoin cash": {"BCH", "Bitcoin Cash"},
}

func resolveCrypto(query string) (string, string, error) {
	qLower := strings.ToLower(strings.TrimSpace(query))

	// Fast path for popular coins (no extra API call)
	if val, ok := popularCoins[qLower]; ok {
		return val.Symbol, val.Name, nil
	}

	// Search API to resolve obscure queries
	safeQuery := url.QueryEscape(qLower)
	searchURL := fmt.Sprintf("https://api.coinpaprika.com/v1/search?q=%s&c=currencies&limit=1", safeQuery)
	resp, err := http.Get(searchURL)
	if err != nil {
		return strings.ToUpper(qLower), query, nil
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return strings.ToUpper(qLower), query, nil
	}

	body, _ := io.ReadAll(resp.Body)
	var searchData CoinPaprikaSearch
	if err := json.Unmarshal(body, &searchData); err != nil {
		return strings.ToUpper(qLower), query, nil
	}

	if len(searchData.Currencies) == 0 {
		return strings.ToUpper(qLower), query, nil
	}

	return searchData.Currencies[0].Symbol, searchData.Currencies[0].Name, nil
}

func formatCryptoMessage(asset *CryptoAsset) string {
	var priceStr string
	if asset.PriceUsd < 0.01 {
		priceStr = fmt.Sprintf("$%.6f", asset.PriceUsd)
	} else if asset.PriceUsd < 1.0 {
		priceStr = fmt.Sprintf("$%.4f", asset.PriceUsd)
	} else {
		priceStr = fmt.Sprintf("$%.2f", asset.PriceUsd)
	}

	loc := time.FixedZone("BDT", 6*60*60)
	currentTime := time.Now().In(loc).Format("02 Jan 2006, 03:04:05 PM")

	text := fmt.Sprintf(`💎 <b>%s (%s)</b> 💎
━━━━━━━━━━━━━━━
💲 <b>Real-Time Price:</b> <code>%s</code>
⚡ <i>Source: %s</i>

⏱ <i>Updated: %s</i>`, asset.Name, asset.Symbol, priceStr, asset.Provider, currentTime)

	return text
}
