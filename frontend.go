package main

import (
	"context"
	"database/sql"
	"fmt"
	"html/template"
	"log"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"

	"go.mongodb.org/mongo-driver/v2/mongo"
)

// rows per page
const pageSize = 50

// the choices of the database dropdown
var choices = []string{"all", "mongo", "sql", "both", "mongoboth", "sqlboth"}

// handlers need the dbs
type App struct {
	db         *sql.DB
	collection *mongo.Collection
}

// one line in the right panel
type Field struct {
	Name     string
	Value    string
	Where    string
	Editable bool
	Input    string
	Step     string
	Options  []string

	// autocomplete for text fields
	Suggestions []string
}

// one column title of the list. a link that sorts by that column
type Header struct {
	Label   string
	URL     string
	Arrow   string
	Eyebrow string
}

// everything the page shows
type PageData struct {
	Results []Row
	Headers []Header
	Query   string
	DB      string
	Sort    string
	Dir     string
	Page    int
	Pages   int
	Total   int
	Prev    int
	Next    int

	// which parts of the data the choice includes
	ShowSQL    bool
	ShowMongo  bool
	ShowShared bool

	// right side. empty if nothing picked
	DetailID   string
	Detail     []Field
	SQLStamp   string
	MongoStamp string
	InSync     bool
	ShowSync   bool

	// product and customer panels, ids are kept in the links
	ProductID  string
	CustomerID string
	Product    *Panel
	Customer   *Panel
}

// the three parts of the data: sql only columns, mongo only columns, shared columns
func includes(choice string) (sqlPart bool, mongoPart bool, sharedPart bool) {
	switch choice {
	case "sql":
		return true, false, false
	case "mongo":
		return false, true, false
	case "both":
		return false, false, true
	case "sqlboth":
		return true, false, true
	case "mongoboth":
		return false, true, true
	}
	return true, true, true
}

// which databases the choice reads from. "both" needs both to check the copies
func usesDatabases(choice string) (usesSQL bool, usesMongo bool) {
	sqlPart, mongoPart, _ := includes(choice)
	return sqlPart || choice == "both", mongoPart || choice == "both"
}

// does the choice include this column?
func visibleColumn(column string, choice string) bool {
	sqlPart, mongoPart, sharedPart := includes(choice)
	switch whereIs(column) {
	case "sql":
		return sqlPart
	case "mongo":
		return mongoPart
	}
	return sharedPart
}

// the column titles of the list, only the columns the choice shows
func listHeaders(data PageData) []Header {
	headers := []Header{}
	for _, sortColumn := range sortColumns {
		if !canSortBy(sortColumn.Column, data.DB) {
			continue
		}
		// first click sorts up, clicking the sorted column again flips it
		next := "asc"
		arrow := ""
		if data.Sort == sortColumn.Column {
			arrow = " ▲"
			if data.Dir == "asc" {
				next = "desc"
			} else {
				arrow = " ▼"
			}
		}
		link := url.Values{
			"q": {data.Query}, "db": {data.DB}, "sort": {sortColumn.Column}, "dir": {next},
			"id": {data.DetailID}, "product": {data.ProductID}, "customer": {data.CustomerID},
		}
		header := Header{Label: sortColumn.Label, URL: "/search?" + link.Encode(), Arrow: arrow}
		if sortColumn.Column == keyColumn {
			header.Eyebrow = "press id to edit"
		}
		headers = append(headers, header)
	}
	return headers
}

// routes and start
func startServer(db *sql.DB, collection *mongo.Collection) {
	app := &App{db: db, collection: collection}
	http.HandleFunc("/", app.handleSearch)
	http.HandleFunc("/update", app.handleUpdate)
	port := getenv("PORT", "8080")
	fmt.Println("Open http://localhost:" + port)
	var handler http.Handler = http.DefaultServeMux
	if verbose {
		handler = logRequests(handler)
	}
	log.Fatal(http.ListenAndServe(":"+port, handler))
}

// print every request and how long it took
func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		start := time.Now()
		next.ServeHTTP(response, request)
		log.Println(request.Method, request.URL, time.Since(start))
	})
}

// row for the list. from the databases the choice reads, glued together
func (app *App) listRow(ctx context.Context, id string, choice string) Row {
	usesSQL, usesMongo := usesDatabases(choice)
	row := Row{keyColumn: id}
	if usesMongo {
		mongoRow, found := getMongoRow(ctx, app.collection, id)
		if found {
			maps.Copy(row, mongoRow)
		}
	}
	// postgres goes last, so its value wins
	if usesSQL {
		sqlRow, found := getSQLRow(ctx, app.db, id)
		if found {
			maps.Copy(row, sqlRow)
		}
	}
	return row
}

// fill right panel. only shows what the choice includes
func (app *App) loadDetail(ctx context.Context, data *PageData, id string, choice string) {
	// fix missed copy before we show
	replicate(ctx, app.db, app.collection, id)

	sqlRow, inSQL := getSQLRow(ctx, app.db, id)
	mongoRow, inMongo := getMongoRow(ctx, app.collection, id)
	if !inSQL && !inMongo {
		return
	}
	data.DetailID = id
	usesSQL, usesMongo := usesDatabases(choice)
	if usesSQL {
		data.SQLStamp = sqlRow["updated_at"]
	}
	if usesMongo {
		data.MongoStamp = mongoRow["updated_at"]
	}
	data.ShowSync = usesSQL && usesMongo
	data.InSync = inSQL && inMongo && sqlRow["updated_at"] == mongoRow["updated_at"]

	for _, column := range allColumns {
		if !visibleColumn(column, choice) {
			continue
		}
		value := sqlRow[column]
		if whereIs(column) == "mongo" || !inSQL {
			value = mongoRow[column]
		}
		input, step := inputFor(column)
		choicesOfColumn := columnOptions[column]
		// the current value must be selectable, even if it is not in the list
		if input == "select" && !slices.Contains(choicesOfColumn, value) {
			choicesOfColumn = append([]string{value}, choicesOfColumn...)
		}
		data.Detail = append(data.Detail, Field{
			Name:     column,
			Value:    value,
			Where:    whereIs(column),
			Editable: canUpdate(column),
			Input:    input,
			Step:     step,
			Options:  choicesOfColumn,

			Suggestions: suggestions[column],
		})
	}
}

// the page: list on left, panels on right
func (app *App) handleSearch(response http.ResponseWriter, request *http.Request) {
	query := request.URL.Query()
	term := query.Get("q")
	choice := query.Get("db")
	if !slices.Contains(choices, choice) {
		choice = "all"
	}
	pageNumber, err := strconv.Atoi(query.Get("page"))
	if err != nil || pageNumber < 1 {
		pageNumber = 1
	}

	// the column to sort by. anything the choice does not show falls back to the id
	sortColumn := query.Get("sort")
	if !canSortBy(sortColumn, choice) {
		sortColumn = keyColumn
	}
	direction := "asc"
	if query.Get("dir") == "desc" {
		direction = "desc"
	}

	ids := searchIDs(request.Context(), app.db, app.collection, term, choice)
	// the ids already come in id order
	if sortColumn != keyColumn || direction == "desc" {
		ids = sortIDs(request.Context(), app.db, app.collection, ids, sortColumn, direction == "desc", choice)
	}
	pageCount := max(1, (len(ids)+pageSize-1)/pageSize)
	pageNumber = min(pageNumber, pageCount)
	start := (pageNumber - 1) * pageSize
	end := min(start+pageSize, len(ids))

	data := PageData{
		Query: term, DB: choice, Sort: sortColumn, Dir: direction,
		Page: pageNumber, Pages: pageCount, Total: len(ids),
		Prev: pageNumber - 1, Next: pageNumber + 1,
	}
	data.ShowSQL, data.ShowMongo, data.ShowShared = includes(choice)
	for _, id := range ids[start:end] {
		data.Results = append(data.Results, app.listRow(request.Context(), id, choice))
	}
	// only one panel is open. product data is in postgres, customer data is in mongo
	data.ProductID = query.Get("product")
	data.CustomerID = query.Get("customer")
	switch {
	case data.ProductID != "" && data.ShowSQL:
		data.Product = productPanel(request.Context(), app.db, data.ProductID, data.ShowShared)
	case data.CustomerID != "" && data.ShowMongo:
		data.Customer = customerPanel(request.Context(), app.collection, data.CustomerID, data.ShowShared)
	case query.Get("id") != "":
		app.loadDetail(request.Context(), &data, query.Get("id"), choice)
	}

	data.Headers = listHeaders(data)

	page, err := template.ParseFiles("templates/index.html")
	if err != nil {
		http.Error(response, err.Error(), http.StatusInternalServerError)
		return
	}
	page.Execute(response, data)
}

// save edit, then go back to same page
func (app *App) handleUpdate(response http.ResponseWriter, request *http.Request) {
	if request.Method != "POST" {
		http.Error(response, "POST only", http.StatusMethodNotAllowed)
		return
	}
	err := updateRow(request.Context(), app.db, app.collection,
		request.FormValue("id"), request.FormValue("field"), request.FormValue("value"))
	if err != nil {
		http.Error(response, err.Error(), http.StatusBadRequest)
		return
	}
	// only the path and query of the referer, so the redirect always stays on this site
	backTo := "/"
	referer, err := url.Parse(request.Referer())
	if err == nil {
		backTo = referer.RequestURI()
	}
	http.Redirect(response, request, backTo, http.StatusSeeOther)
}
