// IMPORTANT NOTE: for testing purposes, all exchanges embed the *ID* into the URL for post requests operating on the user.
// obviously, this is shit for security
// it means anyone with anyone's id can do anything
// that's kinda bad
// so please remember once testing phase is over
// to swap for some actual fucking auth
// thanks, future self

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

var itemHandlers = map[string]func() string { // special shit like coal might have its own handler. add it here

}

type User struct {
	ID int64 `json:"id" db:"id"`
	Username string `json:"username" db:"username"`
	Balance float64 `json:"balance" db:"balance"`
	Pronouns *string `json:"pronouns" db:"pronouns"`
}

type Transaction struct {
	TransactionID int64 `json:"transaction_id" db:"transaction_id"`
	SenderID int64 `json:"sender_id" db:"sender_id"`
	ReceiverID int64 `json:"receiver_id" db:"receiver_id"`
	Amount float64 `json:"amount" db:"amount"`
	Fee *float64 `json:"fee" db:"fee"` // how much is given to the fed reserve
	Timestamp int64 `json:"timestamp" db:"timestamp"` // UNIX timestamp
}

type PoliticalProfile struct { // a person's political profile. 
	ID int64 `json:"id" db:"id"` // their id number
	Party *string `json:"party" db:"party"` // their party
	Rank string `json:"rank" db:"rank"` // the rank they CURRENTLY hold
}

type Candidate struct { // candidates in an election.
	ID int64 `json:"id" db:"id"` // the candidate's ID
	Party string `json:"party" db:"party"` // party they're RUNNING FOR/AS (does not have to match their actual party)
	RunningFor string `json:"running" db:"running"` // the position they're running for
	Votes int64 `json:"votes" db:"votes"` // the amount of votes received
	Election int64 `json:"election" db:"election"` // the election year (annual)
}

type Vote struct { // votes cast in an election.
	CandidateID int64 `json:"candidate" db:"candidate"` // the id of the candidate voted for
	Voter int64 `json:"voter" db:"voter"` // the id of the person who voted
	Election int64 `json:"election" db:"election"` // the election voted in
}

type Collection struct {
	ID int64 `json:"id" db:"id"` // whose collection timer. 
	LastCollection int64 `json:"timestamp" db:"timestamp"` // when they last collected. if less than the time given, then 
}

type Item struct { // an item someone can buy/use
	ItemID int64 `json:"item_id" db:"item_id"`
	Name string `json:"name" db:"name"`
	Description string `json:"desc" db:"desc"`
	OnUse string `json:"on_use" db:"on_use"`
	Value float64 `json:"value" db:"value"`
	Buyable int64 `json:"buyable" db:"buyable"` // could be a bool but sqlite dont have those so
}

type Inventory struct { // somebody's inventory.
	ItemID int64 `json:"item_id" db:"item_id"`
	OwnerID int64 `json:"owner_id" db:"owner_id"`
	Quantity int64 `json:"quantity" db:"quantity"`
}

type DiscordConnection struct {
	UserID int64 `json:"user_id" db:"user_id"`
	DiscordID string `json:"discord_id" db:"discord_id"`
	AccessToken string `json:"-" db:"access_token"`
	RefreshToken string `json:"-" db:"refresh_token"` 
	Expiry int64 `json:"-" db:"expires_in"`
}

var db *sqlx.DB

func getUserByID(id int64) (*User, error) {
	var user User

	err := db.Get(&user, "SELECT * FROM users WHERE id = ?", id)
	if err != nil {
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

// big fuckin function. sends the specified amount from one user to the other, seeing who pays, if it's taxed, and running any extra code (once the transaction is locked) that may need running.
func (sender *User) sendBalance(recipient *User, amount float64, senderPays bool, taxed bool, check func () (error, int)) (int64, error, int) {
	var transaction Transaction

	if sender == nil || recipient == nil {
		return -1, errors.New("Missing user."), http.StatusNotFound
	} else if sender.ID == recipient.ID {
		return -1, errors.New("Cannot pay yourself!"), http.StatusBadRequest
	} else if math.IsNaN(amount) || math.IsInf(amount, 0) {
		return -1, errors.New("That isn't even a number, mate!"), http.StatusBadRequest
	}

	var calculatedFee = 0.0
	var fee *float64 = nil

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
		return -1, err, http.StatusInternalServerError;
	}
	
	defer db.Exec("ROLLBACK;") // i forgot defer existed ngl
	
	if err, code := check(); err != nil {
		return -1, err, code
	}

	var balance float64
	if err = db.QueryRow("SELECT balance FROM users WHERE id = ?", sender.ID).Scan(&balance); err != nil {
		return -1, err, http.StatusInternalServerError
	}

	if amount <= 0.0 && sender.ID != math.MaxInt32 { // the feds can forcibly yoink
		return -1, errors.New("Cannot pay someone a negative amount!"), http.StatusBadRequest
	} else if balance < taken && sender.ID != math.MaxInt32 { // the fed can be in debt
		return -1, errors.New("Insufficient funds."), http.StatusBadRequest
	} 

	if _, err = db.Exec(`
		UPDATE users
		SET balance = balance + ?
		WHERE id = ?;
	`, given, transaction.ReceiverID); err != nil {
		return -1, err, http.StatusInternalServerError
	}

	if _, err = db.Exec(`
		UPDATE users 
		SET balance = balance - ?
		WHERE id = ?;
	`, taken, transaction.SenderID); err != nil {
		return -1, err, http.StatusInternalServerError
	}

	if taxed {
		if _, err = db.Exec(`
			UPDATE users
			SET balance = balance + ?
			WHERE id = ?;
		`, transaction.Fee, math.MaxInt32); err != nil {
			return -1, err, http.StatusInternalServerError
		} 
	}

	var id int64

	if id, err = writeTransaction(&transaction); err != nil {
		return -1, err, http.StatusInternalServerError
	}

	if _, err = db.Exec("COMMIT;"); err != nil {
		return -1, err, http.StatusInternalServerError
	}

	return id, nil, http.StatusOK
}

func getItemFromId(itemID int64) (*Item, error) {
	var item Item
	err := db.Get(&item, "SELECT * FROM items WHERE item_id = ?", itemID)
	return &item, err
}

func getQuantityOfItem(itemID int64, userID int64) (int64, error) {
	var quant int64 = 0
	err := db.QueryRow("SELECT quantity FROM inventories WHERE user_id = ? AND item_id = ?", userID, itemID).Scan(&quant)
	return quant, err
}

func getUserId(req *http.Request) (int64, error) {
	return strconv.ParseInt(req.URL.Query().Get("id"), 10, 0)
}

// returns json giving the amount of items bought, or an error
func itemBuyHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var userID int64
	var err error
	var user *User

	if userID, err = getUserId(r); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}

	if user, err = getUserByID(userID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			http.Error(w, "User does not exist", http.StatusNotFound)
		} else {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
		return
	}

	var buying struct {
		ItemID int64 `json:"item_id"`
		Quantity int64 `json:"quantity"`
	}

	if err = json.NewDecoder(r.Body).Decode(&buying); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}

	if buying.Quantity < 1 {
		http.Error(w, "You can't buy nothing!", http.StatusBadRequest)
		return
	}

	var item *Item = nil

	if item, err = getItemFromId(buying.ItemID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			http.Error(w, "Item does not exist", http.StatusNotFound)
		} else {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
		return
	}

	fed, err := getUserByID(math.MaxInt32);
	if err != nil { 
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return 
	}

	var balance float64

	var buyFunc = func () (error, int) {
		if err := db.QueryRow("SELECT balance FROM users WHERE id = ?", userID).Scan(&balance); err != nil {
			return err, http.StatusInternalServerError
		}

		if balance < item.Value * float64(buying.Quantity) {
			return errors.New("You don't have the funds for that!"), http.StatusBadRequest
		}

		_, err := db.Exec(`
			INSERT INTO inventories (quantity, user_id, item_id)
			VALUES (?, ?, ?)
			ON CONFLICT (user_id, item_id)
			DO UPDATE SET quantity = quantity + excluded.quantity;
		`, buying.Quantity, userID, buying.ItemID); 

		return err, http.StatusInternalServerError
	}

	if _, err, errorCode := user.sendBalance(fed, item.Value * float64(buying.Quantity), false, false, buyFunc); err != nil {
		http.Error(w, err.Error(), errorCode)
		return
	}

	w.WriteHeader(http.StatusOK)
}

// returns json giving the description of the item used (i.e. doing thing with coal or whatever). may add special use items later
func itemUseHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var userID int64
	var err error

	if userID, err = getUserId(r); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}

	if _, err := getUserByID(userID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			http.Error(w, "User does not exist", http.StatusNotFound)
		} else {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
		return
	}

	var use struct {
		ItemID int64 `json:"item_id"`
		Quantity int64 `json:"quantity"`
	}

	if err = json.NewDecoder(r.Body).Decode(&use); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}

	if _, err = getItemFromId(use.ItemID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			http.Error(w, "Item does not exist", http.StatusNotFound)
		} else {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
		return
	}

	if _, err = db.Exec("BEGIN IMMEDIATE;"); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	defer db.Exec("ROLLBACK;")

	var quantity int64
	if quantity, err = getQuantityOfItem(use.ItemID, userID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			http.Error(w, "User does not have any of the item.", http.StatusNotFound)
		} else {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
		return
	}

	if quantity < use.Quantity {
		http.Error(w, "Insufficient amount of items!", http.StatusBadRequest)
		return
	}

	if use.Quantity < 1 {
		http.Error(w, "You can't use nothing!", http.StatusBadRequest)
		return
	}

	if _, err = db.Exec("UPDATE inventories SET quantity = quantity - ? WHERE user_id = ? AND item_id = ?;", use.Quantity, userID, use.ItemID); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	if _, err = db.Exec("COMMIT;"); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	itemUsed, err := getItemFromId(use.ItemID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	var used struct {
		Result string `json:"result"`
	}

	if res, exists := itemHandlers[itemUsed.Name]; exists {
		used.Result = res()
	} else {
		used.Result = itemUsed.OnUse
	}

	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(used)
}

// returns json with the basic info of a user
func userGetHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	ID, err := getUserId(r)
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

// returns simple success string
func payUserHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost { 
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var payment struct {
		Amount float64 `json:"amount"`
		ReceiverID int64 `json:"receiver_id"`
	}

	senderId, err := getUserId(r)
	if err != nil || json.NewDecoder(r.Body).Decode(&payment) != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}

	sender, err := getUserByID(senderId)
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

	transaction, err, errorCode := sender.sendBalance(receiver, payment.Amount, true, taxed, func () (error, int) {return nil, http.StatusOK})
	if err != nil {
		http.Error(w, err.Error(), errorCode)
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

// return json with balance: [the balance]
func balanceHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	id, err := getUserId(r)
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
	json.NewEncoder(w).Encode(balance)
}

// don't let this slip into prod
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
		INSERT INTO users (username, balance, pronouns)
		VALUES (?, ?, ?)
		RETURNING id
	`, user.Username, user.Balance, user.Pronouns).Scan(&user.ID)

	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	log.Printf("Spawned user %d named %s.\n", user.ID, user.Username)

	w.WriteHeader(http.StatusOK)
	w.Write([]byte("Successfully spawned user."))
}

// returns json containing the amount of coins given
func collectHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	id, err := getUserId(r)
	if err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}

	recipient, err := getUserByID(id);
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		} else {
			http.Error(w, "User not found", http.StatusNotFound)
		}
		return
	} 

	sender, err := getUserByID(math.MaxInt32);
	if sender == nil || err != nil { // something's wrong if the sentinel value'd one doesn't exist
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return 
	}

	turrcoins := (rand.Float64() * 10) + 5

	var collect Collection

	check := func () (error, int) {
		err = db.Get(&collect, "SELECT * FROM collections WHERE id = ?", id)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err, http.StatusInternalServerError
		} else if err != nil { // there just aint no row with it
			collect.ID = id
			collect.LastCollection = 0
			log.Printf("User %d has never collected before.\n", id)
		}

		if (collect.LastCollection + (10 * 60)) > time.Now().Unix() { // if it's been less than 10 minutes since their last collection
			theTimeRemaining := time.Unix(collect.LastCollection + (10 * 60) - time.Now().Unix(), 0) 
			log.Printf("User %d tried collecting turrcoins too early (has %d:%d to go).\n", id, theTimeRemaining.Minute(), theTimeRemaining.Second())
			return errors.New("You can't collect yet!"), http.StatusTooEarly
		}

		collect.LastCollection = time.Now().Unix()

		_, err = db.Exec(`
			INSERT INTO collections (id, timestamp)
			VALUES (?, ?)
			ON CONFLICT (id)
			DO UPDATE SET timestamp = EXCLUDED.timestamp;
		`, collect.ID, collect.LastCollection)

		return err, http.StatusInternalServerError
	}

	if _, err, errorCode := sender.sendBalance(recipient, turrcoins, false, false, check); err != nil {
		log.Print(err)
		http.Error(w, err.Error(), errorCode)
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
			pronouns TEXT NULL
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

	if _, err = db.Exec(`
		CREATE TABLE IF NOT EXISTS items (
			item_id INTEGER PRIMARY KEY,
			name TEXT NOT NULL UNIQUE,
			desc TEXT NOT NULL DEFAULT "description",
			on_use TEXT NOT NULL DEFAULT "you used item.",
			value REAL NOT NULL DEFAULT 0.0,
			buyable INTEGER NOT NULL DEFAULT 1 CHECK (buyable IN (0, 1))
		);
	`); err != nil {
		log.Fatal(err)
	}

	if _, err = db.Exec(`
		CREATE TABLE IF NOT EXISTS inventories (
			item_id INTEGER NOT NULL,
			user_id INTEGER NOT NULL,
			quantity INTEGER NOT NULL DEFAULT 1 CHECK (quantity >= 0),
			PRIMARY KEY (item_id, user_id),
			FOREIGN KEY (item_id) REFERENCES items(item_id) ON DELETE RESTRICT,
			FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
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
	mux.HandleFunc("/use", itemUseHandler)
	mux.HandleFunc("/buy", itemBuyHandler)

	log.Fatal(http.ListenAndServe(":8080", mux))
}
