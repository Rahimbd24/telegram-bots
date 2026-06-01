package main

import (
	"os"
	"sync"
)

var authenticatedUsers = struct {
	sync.RWMutex
	m map[int64]bool
}{m: make(map[int64]bool)}

func isAuthenticated(chatID int64) bool {
	authenticatedUsers.RLock()
	defer authenticatedUsers.RUnlock()
	return authenticatedUsers.m[chatID]
}

func authenticateUser(chatID int64) {
	authenticatedUsers.Lock()
	defer authenticatedUsers.Unlock()
	authenticatedUsers.m[chatID] = true
}

func getBotPassword() string {
	pwd := os.Getenv("BOT_PASSWORD")
	if pwd == "" {
		return "Rahimbd123"
	}
	return pwd
}
