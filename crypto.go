package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

type CryptoCompareResponse struct {
	USD float64 `json:"USD"`
}

type CoinGeckoResponse map[string]struct {
	USD float64 `json:"usd"`
}

func RunCryptoBot(token string) {
	bot, err := tgbotapi.NewBotAPI(token)
	if err != nil {
		log.Panicf("Crypto bot failed to initialize: %v", err)
	}

	log.Printf("Authorized on account %s (Crypto Bot)", bot.Self.UserName)

	u := tgbotapi.NewUpdate(0)
	u.Timeout = 60

	updates := bot.GetUpdatesChan(u)

	for update := range updates {
		if update.Message == nil {
			continue
		}

		if !update.Message.IsCommand() && update.Message.Text != "" {
			ticker := strings.ToUpper(strings.TrimSpace(update.Message.Text))
			go handleCryptoMessage(bot, update.Message.Chat.ID, ticker)
		} else if update.Message.IsCommand() && update.Message.Command() == "start" {
			msg := tgbotapi.NewMessage(update.Message.Chat.ID, "Welcome! Send me any crypto ticker (e.g., BTC, ETH) or name to get its current price in USD.")
			bot.Send(msg)
		}
	}
}

func handleCryptoMessage(bot *tgbotapi.BotAPI, chatID int64, ticker string) {
	price, err := getCryptoPrice(ticker)
	var responseText string
	if err != nil {
		responseText = fmt.Sprintf("Sorry, I couldn't fetch the price for '%s'. Error: %v", ticker, err)
	} else {
		responseText = fmt.Sprintf("The current price of %s is $%.2f USD", ticker, price)
	}

	msg := tgbotapi.NewMessage(chatID, responseText)
	bot.Send(msg)
}

func getCryptoPrice(ticker string) (float64, error) {
	// Try CryptoCompare first (Primary)
	url := fmt.Sprintf("https://min-api.cryptocompare.com/data/price?fsym=%s&tsyms=USD", ticker)
	resp, err := http.Get(url)
	if err == nil {
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			body, _ := io.ReadAll(resp.Body)
			var data CryptoCompareResponse
			if err := json.Unmarshal(body, &data); err == nil && data.USD > 0 {
				return data.USD, nil
			}
		}
	}

	// Fallback to CoinGecko
	cgTicker := strings.ToLower(ticker)
	
	// 1. Try CoinGecko Search API to get the correct ID
	searchUrl := fmt.Sprintf("https://api.coingecko.com/api/v3/search?query=%s", cgTicker)
	searchResp, err := http.Get(searchUrl)
	var coinId string
	if err == nil {
		defer searchResp.Body.Close()
		if searchResp.StatusCode == http.StatusOK {
			body, _ := io.ReadAll(searchResp.Body)
			var searchData struct {
				Coins []struct {
					Id     string `json:"id"`
					Symbol string `json:"symbol"`
				} `json:"coins"`
			}
			if err := json.Unmarshal(body, &searchData); err == nil && len(searchData.Coins) > 0 {
				// We pick the first search result
				coinId = searchData.Coins[0].Id
			}
		}
	}

	if coinId == "" {
		coinId = cgTicker // fallback to using user input directly if search fails
	}

	// 2. Fetch price using CoinGecko ID
	cgUrl := fmt.Sprintf("https://api.coingecko.com/api/v3/simple/price?ids=%s&vs_currencies=usd", coinId)
	cgResp, err := http.Get(cgUrl)
	if err != nil {
		return 0, fmt.Errorf("network error on fallback API")
	}
	defer cgResp.Body.Close()

	if cgResp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("fallback API returned status %d", cgResp.StatusCode)
	}

	body, _ := io.ReadAll(cgResp.Body)
	var cgData CoinGeckoResponse
	if err := json.Unmarshal(body, &cgData); err != nil {
		return 0, fmt.Errorf("failed to parse fallback API response")
	}

	if priceData, ok := cgData[coinId]; ok {
		return priceData.USD, nil
	}

	return 0, fmt.Errorf("cryptocurrency not found")
}
