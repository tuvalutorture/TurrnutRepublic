package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"math"
	"math/rand/v2"
	"net/http"
	"strconv"
	"time"

	"github.com/jmoiron/sqlx"
	_ "modernc.org/sqlite"
)

type User struct {
	ID int64 `json:"id" db:"id"`
	Username string `json:"username" db:"username"`
	Balance float64 `json:"balance" db:"balance"`
	Pronouns *string `json:"pronouns" db:"pronouns"`
	DiscordID *string `json:"discord_id" db:"discord_id"`
}

type Transaction struct {
	TransactionID int64 `json:"transaction_id" db:"transaction_id"`
	SenderID int64 `json:"sender_id" db:"sender_id"`
	ReceiverID int64 `json:"receiver_id" db:"receiver_id"`
	Amount float64 `json:"amount" db:"amount"`
	Fee *float64 `json:"fee" db:"fee"` // how much is given to the fed reserve
	Timestamp int64 `json:"timestamp" db:"timestamp"` // UNIX timestamp
}

type Election struct {

}

type PoliticalProfile struct {
	ID int64 `json:"id" db:"id"`
	Party *string `json:"party" db:"party"`

}

type Collection struct {
	ID int64 `json:"id" db:"id"` // whose collection timer. 
	LastCollection int64 `json:"timestamp" db:"timestamp"` // when they last collected. if less than the time given, then 
}

var db *sqlx.DB

func getUserByID(id int64) (*User, error) {
	var user User

	err := db.Get(&user, "SELECT * FROM users WHERE id = ?", id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errors.New("user not found")
		}
		log.Print(err)
		return nil, err
	}

	return &user, nil
}

func writeTransaction(transaction *Transaction) (int64, error) {
	var id int64
	err := db.QueryRow(`
		INSERT INTO transactions (sender_id, receiver_id, amount, fee, timestamp)
		VALUES (?, ?, ?, ?, ?)
		RETURNING transaction_id
	`, transaction.SenderID, transaction.ReceiverID, transaction.Amount, transaction.Fee, transaction.Timestamp).Scan(&id)
	return id, err
}

func sendBalance(sender *User, recipient *User, amount float64, senderPays bool, taxed bool) (int64, error) {
	var transaction Transaction

	if sender == nil || recipient == nil {
		return -1, errors.New("Missing user.")
	} else if sender.ID == recipient.ID {
		return -1, errors.New("Cannot pay yourself!")
	}

	var calculatedFee = 0.0
	var fee *float64 = nil

	db.Begin()

	if taxed {
		calculatedFee = amount * 0.025
		fee = &calculatedFee
	}

	transaction.SenderID = sender.ID
	transaction.ReceiverID = recipient.ID
	transaction.Amount = amount
	transaction.Fee = fee
	transaction.Timestamp = time.Now().Unix()

	var given float64 = transaction.Amount
	var taken float64 = transaction.Amount

	if taxed && senderPays {
		taken += calculatedFee
	} else if taxed {
		given -= calculatedFee
	}

	var err error

	if _, err = db.Exec("BEGIN IMMEDIATE;"); err != nil {
		return -1, err;
	}
	
	if amount <= 0.0 && sender.ID != math.MaxInt32 { // the feds can forcibly yoink
		db.Exec("ROLLBACK;")
		return -1, errors.New("Cannot pay someone a negative amount!")	
	} else if sender.Balance < taken && sender.ID != math.MaxInt32 { // the fed can be in debt
		db.Exec("ROLLBACK;")
		return -1, errors.New("Insufficient funds.")
	} 

	if _, err = db.Exec(`
		UPDATE users
		SET balance = balance + ?
		WHERE id = ?;
	`, given, transaction.ReceiverID); err != nil {
		db.Exec("ROLLBACK;")
		return -1, err
	}

	if _, err = db.Exec(`
		UPDATE users 
		SET balance = balance - ?
		WHERE id = ?;
	`, taken, transaction.SenderID); err != nil {
		db.Exec("ROLLBACK;")
		return -1, err
	}

	if taxed {
		if _, err = db.Exec(`
			UPDATE users
			SET balance = balance + ?
			WHERE id = ?;
		`, transaction.Fee, math.MaxInt32); err != nil {
			db.Exec("ROLLBACK;")
			return -1, err;
		} 
	}

	var id int64

	if id, err = writeTransaction(&transaction); err != nil {
		db.Exec("ROLLBACK;")
		return -1, err
	}

	if _, err = db.Exec("COMMIT;"); err != nil {
		db.Exec("ROLLBACK;")
		return -1, err
	}

	log.Print("a transaction WAS made")

	return id, nil
}

func userGetHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	idstr := r.URL.Query().Get("id")

	ID, err := strconv.ParseInt(idstr, 10, 0)
	if err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}

	user, err := getUserByID(ID)
	if err != nil {
		http.Error(w, "User not found", http.StatusNotFound)
		return
	}

	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(&user)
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

	sender, err := getUserByID(payment.SenderID)
	if err != nil {
		http.Error(w, "Sender not found", http.StatusNotFound)
		return
	}

	receiver, err := getUserByID(payment.ReceiverID)
	if err != nil {
		http.Error(w, "Receiver not found", http.StatusNotFound)
		log.Printf("Sender %s attempted to pay non-existent receiver with ID %d\n", sender.Username, payment.ReceiverID)
		return
	}

	var taxed bool = payment.ReceiverID != math.MaxInt32

	transaction, err := sendBalance(sender, receiver, payment.Amount, true, taxed)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	var fee sql.NullFloat64

	err = db.QueryRow("SELECT fee FROM transactions WHERE transaction_id = ?", transaction).Scan(&fee)

	if fee.Valid {
		log.Printf("Payment successful: %s paid %.2f to %s (minus %f)\n", sender.Username, payment.Amount, receiver.Username, fee.Float64)
	} else {
		log.Printf("Payment successful: %s paid %.2f to %s\n", sender.Username, payment.Amount, receiver.Username)
	}

	w.WriteHeader(http.StatusOK)
	w.Write([]byte("Payment successful"))
}

func balanceHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var idString string = r.URL.Query().Get("id")
	id, err := strconv.ParseInt(idString, 10, 0)

	if err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}
	
	var balance struct {
		Coins float64 `json:"balance" db:"balance"`
	}

	err = db.QueryRow("SELECT balance FROM users WHERE id = ?", id).Scan(&balance.Coins)
	
	if err != nil {
		http.Error(w, "User not found", http.StatusNotFound)
		return
	}

	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(&balance.Coins)
}

func testingMakeNewUser(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var user User
	err := json.NewDecoder(r.Body).Decode(&user)
	if err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}

	err = db.QueryRow(`
		INSERT INTO users (username, balance, pronouns, discord_id)
		VALUES (?, ?, ?, ?)
		RETURNING id
	`, user.Username, user.Balance, user.Pronouns, user.DiscordID).Scan(&user.ID)

	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	log.Printf("Spawned user %d named %s.\n", user.ID, user.Username)

	w.WriteHeader(http.StatusOK)
	w.Write([]byte("Successfully spawned user."))
}

func collectHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var idString string = r.URL.Query().Get("id")
	id, err := strconv.ParseInt(idString, 10, 0)

	if err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}

	recipient, err := getUserByID(id);

	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	} else if recipient == nil {
		http.Error(w, "User not found", http.StatusNotFound)
		return
	}

	var collect Collection
	err = db.Get(&collect, "SELECT * FROM collections WHERE id = ?", id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	} else if err != nil { // there just aint no row with it
		collect.ID = id
		collect.LastCollection = 0
		log.Printf("User %d has never collected before.\n", id)
	}

	if (collect.LastCollection + (10 * 60)) > time.Now().Unix() { // if it's been less than 10 minutes since their last collection
		theTimeRemaining := time.Unix(collect.LastCollection + (10 * 60) - time.Now().Unix(), 0) 
		log.Printf("User %d tried collecting turrcoins too early (has %d:%d to go).\n", id, theTimeRemaining.Minute(), theTimeRemaining.Second())
		http.Error(w, "You can't collect yet!", http.StatusTooEarly)
		return
	}

	collect.LastCollection = time.Now().Unix()

	_, err = db.Exec(`
		INSERT INTO collections (id, timestamp)
		VALUES (?, ?)
		ON CONFLICT (id)
		DO UPDATE SET timestamp = EXCLUDED.timestamp;
	`, collect.ID, collect.LastCollection)

	sender, err := getUserByID(math.MaxInt32);
	if sender == nil || err != nil { // something's wrong if the sentinel value'd one doesn't exist
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	turrcoins := (rand.Float64() * 10) + 5

	if _, err = sendBalance(sender, recipient, turrcoins, false, false); err != nil {
		log.Print(err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	var success struct {
		Count float64 `json:"coins"`
		Timestamp int64 `json:"timestamp"` 
	}

	success.Count = turrcoins
	success.Timestamp = collect.LastCollection

	log.Printf("User %d collected %f turrcoins.\n", id, turrcoins)
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(&success)
}

func main() {
	var err error

	if db, err = sqlx.Connect("sqlite", "./turrnut.db?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)"); err != nil {
		log.Fatal(err)
	}

	db.SetMaxOpenConns(1)

	defer db.Close()
	
	if _, err = db.Exec(`
		CREATE TABLE IF NOT EXISTS users (
			id INTEGER PRIMARY KEY,
			username TEXT NOT NULL,
			balance REAL NOT NULL DEFAULT 0.0,
			pronouns TEXT NULL,
			discord_id TEXT NULL UNIQUE
		);
	`); err != nil {
		log.Fatal(err)
	}

	if _, err = db.Exec(`
		CREATE TABLE IF NOT EXISTS transactions (
			transaction_id INTEGER PRIMARY KEY,
			sender_id INTEGER NOT NULL,
			receiver_id INTEGER NOT NULL,
			amount REAL NOT NULL,
			fee REAL NULL,
			timestamp INTEGER NOT NULL
		);
	`); err != nil {
		log.Fatal(err)
	}

	if _, err = db.Exec(`CREATE TABLE IF NOT EXISTS collections (id INTEGER PRIMARY KEY, timestamp INTEGER NOT NULL DEFAULT 0);`); err != nil {
		log.Fatal(err)
	}

	var exists bool

	if err = db.QueryRow("SELECT EXISTS(SELECT 1 FROM users WHERE id = ?)", math.MaxInt32).Scan(&exists); err != nil {
		log.Fatal(err)
	}
	
	if !exists {
		var id int64
		db.QueryRow("INSERT INTO users (id, username) VALUES (?, ?) RETURNING id", math.MaxInt32, "Federal Reserve").Scan(&id)
		log.Printf("Created federal reserve (%d).\n", id)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/pay", payUserHandler)
	mux.HandleFunc("/balance", balanceHandler)
	mux.HandleFunc("/users", userGetHandler)
	mux.HandleFunc("/spawn", testingMakeNewUser)
	mux.HandleFunc("/collect", collectHandler)

	log.Fatal(http.ListenAndServe(":8080", mux))
}
