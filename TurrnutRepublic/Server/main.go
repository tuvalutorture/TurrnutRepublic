package main

import (
	"database/sql"
	"encoding/json"
	"log"
	"net/http"
	"strconv"

	_ "modernc.org/sqlite"
)

type User struct {
	ID int64 `json:"id" db:"id"`
	Username string `json:"username" db:"username"`
	Money float64 `json:"money" db:"money"`
	DiscordID string `json:"discord_id" db:"discord_id"`
}

var users = map[int64]User{
	321: {Username: "Turrnut", Money: 100.0, ID: 321, DiscordID: "123456789012345678"},
	123: {Username: "Tuvalutorture", Money: 50.0, ID: 123, DiscordID: "987654321098765432"},
}

var discordIDToUserID = map[string]int64{
	"123456789012345678": 321,
	"987654321098765432": 123,
}

var db *sql.DB

func userGetHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	idstr := r.URL.Query().Get("ID")
	log.Print(idstr);

	ID, err := strconv.ParseInt(idstr, 10, 0)
	if err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}

	user, exists := users[ID]
	if !exists {
		http.Error(w, "User not found", http.StatusNotFound)
		return
	}

	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(&user)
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
	var err error
	db, err = sql.Open("sqlite", "./turrnut.db?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)")

	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	_, err = db.Exec(`
		CREATE TABLE IF NOT EXISTS users (
			id INTEGER PRIMARY KEY,
			username TEXT NOT NULL,
			money REAL NOT NULL DEFAULT 0.0,
			discord_id TEXT NOT NULL UNIQUE
		);
	`)
	
	if err != nil {
		log.Fatal(err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/pay", payUserHandler)
	mux.HandleFunc("/money", moneyHandler)
	mux.HandleFunc("/register", userSpawnHandler)
	mux.HandleFunc("/users", userGetHandler)

	log.Println("Hello, World!")
	if err := http.ListenAndServe(":8080", mux); err != nil {
		log.Fatal(err)
	}
}
