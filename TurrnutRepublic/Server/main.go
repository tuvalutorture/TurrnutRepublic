package main

import (
	"log"
	"net/http"
	"encoding/json"
)

type User struct {
	Username string `json:"username"`
	Money float64 `json:"money"`
	ID int64 `json:"id"`
	DiscordID string `json:"discord_id"`
}

var users = map[int64]User{
	321: {Username: "Turrnut", Money: 100.0, ID: 321, DiscordID: "123456789012345678"},
	123: {Username: "Tuvalutorture", Money: 50.0, ID: 123, DiscordID: "987654321098765432"},
}

var discordIDToUserID = map[string]int64{
	"123456789012345678": 321,
	"987654321098765432": 123,
}

func userSpawnHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var newUser struct {
		Username string `json:"username"`
		DiscordID string `json:"discord_id"`
	}

	if err := json.NewDecoder(r.Body).Decode(&newUser); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}

	if _, exists := discordIDToUserID[newUser.DiscordID]; exists {
		http.Error(w, "User already exists", http.StatusConflict)
		return
	}

	newID := int64(len(users) + 1)
	user := User{
		Username: newUser.Username,
		Money: 0.0,
		ID: newID,
		DiscordID: newUser.DiscordID,
	}

	users[newID] = user
	discordIDToUserID[newUser.DiscordID] = newID

	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(user)

	log.Printf("Welcome to the club, %s", user.Username)
}

func payUserHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost { 
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var payment struct {
		Amount float64 `json:"amount"`
		SenderID int64 `json:"sender_id"`
		ReceiverID int64 `json:"receiver_id"`
	}

	if err := json.NewDecoder(r.Body).Decode(&payment); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}

	sender, senderExists := users[payment.SenderID]
	if !senderExists {
		http.Error(w, "Sender not found", http.StatusNotFound)
		return
	}

	receiver, receiverExists := users[payment.ReceiverID]
	if !receiverExists {
		http.Error(w, "Receiver not found", http.StatusNotFound)
		log.Printf("Sender %s attempted to pay non-existent receiver with ID %d", sender.Username, payment.ReceiverID)
		return
	}

	if receiver.ID == sender.ID {
		http.Error(w, "Cannot pay yourself", http.StatusBadRequest)
		log.Printf("Sender %s attempted to pay themselves like a fucking idiot lmaooo", sender.Username)
		return
	}

	if sender.Money < payment.Amount {
		http.Error(w, "Insufficient funds", http.StatusBadRequest)
		log.Printf("Sender %s attempted to pay %.2f to %s but has insufficient funds (%.2f)", sender.Username, payment.Amount, receiver.Username, sender.Money)
		return
	}

	sender.Money -= payment.Amount
	receiver.Money += payment.Amount
	
	users[payment.SenderID] = sender
	users[payment.ReceiverID] = receiver

	log.Printf("Payment successful: %s paid %.2f to %s", sender.Username, payment.Amount, receiver.Username)
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("Payment successful"))
}

func moneyHandler(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("Money"))
}

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("/pay", payUserHandler)
	mux.HandleFunc("/money", moneyHandler)
	mux.HandleFunc("/register", userSpawnHandler)
	log.Println("Hello, World!")
	if err := http.ListenAndServe(":8080", mux); err != nil {
		log.Fatal(err)
	}
}
