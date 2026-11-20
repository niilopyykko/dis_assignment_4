package main

import (
	"database/sql"
	"html/template"
	"log"
	"net/http"

	"go.mongodb.org/mongo-driver/v2/mongo"
)

// so the handlers can reach the dbs
type App struct {
	db   *sql.DB
	coll *mongo.Collection
}

// what the page needs
type PageData struct {
	Results []Row
	Query   string
	DB      string
}

// routes + start
func startServer(db *sql.DB, coll *mongo.Collection) {
	app := &App{db: db, coll: coll}
	http.HandleFunc("/", app.handleIndex)
	http.HandleFunc("/search", app.handleSearch)
	http.HandleFunc("/update", app.handleUpdate)
	log.Fatal(http.ListenAndServe(":"+getenv("PORT", "8080"), nil))
}

// main page
func (a *App) handleIndex(w http.ResponseWriter, r *http.Request) {
	tmpl, err := template.ParseFiles("templates/index.html")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	tmpl.Execute(w, PageData{DB: "all"})
}

// search page
func (a *App) handleSearch(w http.ResponseWriter, r *http.Request) {
	term := r.URL.Query().Get("q")
	choice := r.URL.Query().Get("db")

	var results []Row
	switch choice {
	case "sql":
		results = searchSQL(r.Context(), a.db, term)
	case "mongo":
		results = searchMongo(r.Context(), a.coll, term)
	case "both":
		// only the rows that are in both dbs
		for _, row := range searchAll(r.Context(), a.db, a.coll, term) {
			if row["source"] == "both" {
				results = append(results, row)
			}
		}
	default:
		results = searchAll(r.Context(), a.db, a.coll, term)
	}
	if choice != "sql" && choice != "mongo" && choice != "both" {
		choice = "all"
	}
	// only searchAll sets source
	if choice == "sql" || choice == "mongo" {
		for _, row := range results {
			row["source"] = choice
		}
	}

	tmpl, err := template.ParseFiles("templates/index.html")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	tmpl.Execute(w, PageData{Results: results, Query: term, DB: choice})
}

// update, then back to /
func (a *App) handleUpdate(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	id := r.FormValue("id")
	field := r.FormValue("field")
	value := r.FormValue("value")

	updateRow(r.Context(), a.db, a.coll, id, field, value)
	// back to the same search
	back := r.Referer()
	if back == "" {
		back = "/"
	}
	http.Redirect(w, r, back, http.StatusSeeOther)
}
