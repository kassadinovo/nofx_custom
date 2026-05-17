// +build ignore

package main

import (
	"fmt"
	"os"
	"time"

	"github.com/joho/godotenv"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"nofx/crypto"
	"nofx/mcp"
	"nofx/store"
)

func main() {
	// 1. Load .env
	if err := godotenv.Load(); err != nil {
		fmt.Println("Warning: .env load failed:", err)
	}

	// 2. Init crypto service
	cs, err := crypto.NewCryptoService()
	if err != nil {
		fmt.Println("Crypto init failed:", err)
		os.Exit(1)
	}
	crypto.SetGlobalCryptoService(cs)

	// 3. Connect to SQLite DB
	db, err := gorm.Open(sqlite.Open("data/data.db"), &gorm.Config{})
	if err != nil {
		fmt.Println("DB open failed:", err)
		os.Exit(1)
	}

	// 4. Load AI model config
	var aiModel store.AIModel
	if err := db.Where("id = ?", "fcd9b8e0-d77c-4b7a-9858-ead4e978fe2e_deepseek").First(&aiModel).Error; err != nil {
		fmt.Println("AI model not found:", err)
		os.Exit(1)
	}

	fmt.Printf("AI Model: ID=%s Provider=%s URL=%s Model=%s\n",
		aiModel.ID, aiModel.Provider, aiModel.CustomAPIURL, aiModel.CustomModelName)

	apiKey := string(aiModel.APIKey)
	if len(apiKey) > 8 {
		fmt.Printf("API Key: %s...%s\n", apiKey[:4], apiKey[len(apiKey)-4:])
	}

	// 5. Create MCP client
	var mcpClient mcp.AIClient
	if aiModel.Provider == "custom" {
		mcpClient = mcp.New()
	} else {
		mcpClient = mcp.NewAIClientByProvider(aiModel.Provider)
	}
	if mcpClient == nil {
		mcpClient = mcp.New()
	}
	mcpClient.SetAPIKey(apiKey, aiModel.CustomAPIURL, aiModel.CustomModelName)

	var providerName, modelName, baseURL string
	if embedder, ok := mcpClient.(mcp.ClientEmbedder); ok {
		base := embedder.BaseClient()
		providerName = base.Provider
		modelName = base.Model
		baseURL = base.BaseURL
		base.HTTPClient.Timeout = 300 * time.Second
	}
	fmt.Printf("MCP Client: Provider=%s Model=%s BaseURL=%s\n", providerName, modelName, baseURL)

	// 6. Load prompts
	systemPrompt, err := os.ReadFile("cycle1087_system_prompt.txt")
	if err != nil {
		fmt.Println("Failed to read system prompt:", err)
		os.Exit(1)
	}
	userPrompt, err := os.ReadFile("cycle1087_input_prompt.txt")
	if err != nil {
		fmt.Println("Failed to read user prompt:", err)
		os.Exit(1)
	}

	fmt.Printf("\nSystem Prompt: %d chars\n", len(systemPrompt))
	fmt.Printf("User Prompt: %d chars\n", len(userPrompt))

	// 7. Call AI
	fmt.Println("\n=== Calling AI (GLM-5.1) ===")
	start := time.Now()
	resp, err := mcpClient.CallWithMessages(string(systemPrompt), string(userPrompt))
	elapsed := time.Since(start)
	if err != nil {
		fmt.Println("AI call failed:", err)
		os.Exit(1)
	}

	fmt.Printf("\n=== Response (took %v) ===\n", elapsed)
	fmt.Println(resp)

	// Also save to file
	os.WriteFile("cycle1087_replay_response.txt", []byte(resp), 0644)
	fmt.Println("\nSaved to cycle1087_replay_response.txt")
}
