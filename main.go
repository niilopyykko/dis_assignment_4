package main

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/csv"
	"fmt"
	"log"
	"math"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// one row: column name -> text
type Row map[string]string

// id of a row
const keyColumn = "transaction_id"

// in both dbs (copied between them)
var bothColumns = []string{
	"transaction_id", "order_id", "customer_id", "product_id", "store_id", "order_date",
	"order_time", "order_year", "order_status", "sales_channel", "country", "sales_amount",
}

// only in postgres
var sqlOnlyColumns = []string{
	"store_name", "region", "city", "product_name", "product_category", "product_subcategory",
	"quantity", "unit_price", "discount_percentage", "cost_amount", "profit", "inventory_level",
}

// only in mongo
var mongoOnlyColumns = []string{
	"customer_name", "customer_age", "customer_gender", "customer_segment", "customer_rating",
	"sales_representative", "promotion_code", "return_flag", "return_reason",
	"shipping_method", "delivery_days", "payment_method",
}

// csv must have all of these
var allColumns = slices.Concat(bothColumns, sqlOnlyColumns, mongoOnlyColumns)

// the data columns each db holds
var sqlDataColumns = slices.Concat(bothColumns, sqlOnlyColumns)
var mongoDataColumns = slices.Concat(bothColumns, mongoOnlyColumns)

// plus updated_at = version, newer wins in replication
var sqlColumns = slices.Concat(sqlDataColumns, []string{"updated_at"})
var mongoColumns = slices.Concat(mongoDataColumns, []string{"updated_at"})

// where does column live: "sql", "mongo" or "both"
func whereIs(column string) string {
	if slices.Contains(sqlOnlyColumns, column) {
		return "sql"
	}
	if slices.Contains(mongoOnlyColumns, column) {
		return "mongo"
	}
	return "both"
}

// not listed = text
var columnType = map[string]string{
	"customer_age": "int", "quantity": "int", "delivery_days": "int",
	"customer_rating": "int", "inventory_level": "int", "order_year": "int",
	"unit_price": "float", "discount_percentage": "float", "sales_amount": "float",
	"cost_amount": "float", "profit": "float",
	"order_date": "date", "order_time": "time",
}

// text -> real type for db. empty = NULL
func toValue(column string, text string) (any, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, nil
	}
	switch columnType[column] {
	case "int":
		// csv has 28.0, so parse as float first
		number, err := strconv.ParseFloat(text, 64)
		if err != nil || number != math.Trunc(number) {
			return nil, fmt.Errorf("%s must be a whole number", column)
		}
		return int64(number), nil
	case "float":
		number, err := strconv.ParseFloat(text, 64)
		if err != nil {
			return nil, fmt.Errorf("%s must be a number", column)
		}
		return number, nil
	case "date":
		date, err := time.Parse(time.DateOnly, text)
		if err != nil {
			return nil, fmt.Errorf("%s must look like 2025-01-31", column)
		}
		return date, nil
	case "time":
		_, err := time.Parse(time.TimeOnly, text)
		if err != nil {
			return nil, fmt.Errorf("%s must look like 13:45:00", column)
		}
		return text, nil
	}
	return text, nil
}

// mongo value -> text
func toText(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case int64:
		return strconv.FormatInt(typed, 10)
	case float64:
		return strconv.FormatFloat(typed, 'f', 2, 64)
	case bson.DateTime:
		return typed.Time().UTC().Format(time.DateOnly)
	}
	return fmt.Sprint(value)
}

// now as text, same length always so string compare works
func now() string {
	return time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
}

// environment variable, or the fallback if it is empty
func getenv(name string, fallback string) string {
	return cmp.Or(os.Getenv(name), fallback)
}

// "-v" after the command prints more progress
var verbose = slices.Contains(os.Args, "-v")

func main() {
	ctx := context.Background()

	db := connectPostgres(ctx)
	defer db.Close()

	client := connectMongo(ctx)
	defer client.Disconnect(ctx)
	collection := client.Database("assignment_db").Collection("sales")

	fmt.Println("Connected to both databases")
	setupSchema(ctx, db)

	// "go run . load" = reload the csv and quit
	if len(os.Args) > 1 && os.Args[1] == "load" {
		fillDatabases(ctx, db, collection)
		return
	}
	// dropdown values are saved last, so none means no finished load yet
	if !readOptions(ctx, db) {
		fillDatabases(ctx, db, collection)
	}
	startServer(db, collection)
}

// load the csv, then save the dropdown values
func fillDatabases(ctx context.Context, db *sql.DB, collection *mongo.Collection) {
	fmt.Println("Loading the data into both databases. This may take 1-5 minutes...")
	loadData(ctx, db, collection, getenv("CSV_PATH", "data/Sales_transactions_2022_2025.csv"))
	fmt.Println("Working out the dropdown values...")
	loadOptions(ctx, db, collection)
	saveOptions(ctx, db)
	fmt.Println("Done")
}

// make table if missing
func setupSchema(ctx context.Context, db *sql.DB) {
	schema, err := os.ReadFile("schema.sql")
	if err != nil {
		log.Fatal(err)
	}
	_, err = db.ExecContext(ctx, string(schema))
	if err != nil {
		log.Fatal(err)
	}
}

func connectPostgres(ctx context.Context) *sql.DB {
	address := fmt.Sprintf("postgres://%s:%s@%s:5432/%s?sslmode=disable",
		getenv("POSTGRES_USER", "postgres"),
		getenv("POSTGRES_PASSWORD", ""),
		getenv("POSTGRES_HOST", "localhost"),
		getenv("POSTGRES_DB", "postgres"))
	db, err := sql.Open("pgx", address)
	if err != nil {
		log.Fatal(err)
	}
	err = db.PingContext(ctx)
	if err != nil {
		log.Fatal(err)
	}
	return db
}

func connectMongo(ctx context.Context) *mongo.Client {
	address := fmt.Sprintf("mongodb://%s:%s@%s:27017",
		getenv("MONGO_INITDB_ROOT_USERNAME", "root"),
		getenv("MONGO_INITDB_ROOT_PASSWORD", ""),
		getenv("MONGO_HOST", "localhost"))
	// give up fast if mongo is down
	clientOptions := options.Client().ApplyURI(address).SetServerSelectionTimeout(3 * time.Second)
	client, err := mongo.Connect(clientOptions)
	if err != nil {
		log.Fatal(err)
	}
	err = client.Ping(ctx, nil)
	if err != nil {
		log.Fatal(err)
	}
	return client
}

// each csv row cut by column: sql part to postgres, mongo part to mongo
func loadData(ctx context.Context, db *sql.DB, collection *mongo.Collection, path string) {
	file, err := os.Open(path)
	if err != nil {
		log.Fatal(err)
	}
	defer file.Close()
	records, err := csv.NewReader(file).ReadAll()
	if err != nil {
		log.Fatal(err)
	}

	// header to lowercase so it matches our names
	header := []string{}
	for _, headerName := range records[0] {
		header = append(header, strings.ToLower(strings.TrimSpace(headerName)))
	}
	for _, column := range allColumns {
		if !slices.Contains(header, column) {
			log.Fatal("column missing from csv: ", column)
		}
	}

	// id -> whole record. to catch identical duplicates
	seen := map[string]string{}
	skipped := 0
	rows := []Row{}
	for _, record := range records[1:] {
		row := Row{}
		for position, column := range header {
			row[column] = record[position]
		}
		wholeRecord := strings.Join(record, "\x00")
		earlierRecord, isDuplicate := seen[row[keyColumn]]
		if isDuplicate {
			if earlierRecord != wholeRecord {
				log.Fatal("same id but different data: ", row[keyColumn])
			}
			skipped++
			continue
		}
		seen[row[keyColumn]] = wholeRecord
		rows = append(rows, row)
	}
	fmt.Println("Skipped", skipped, "identical duplicates")

	cleanRows(rows)

	for index, row := range rows {
		if index%5000 == 0 {
			fmt.Printf("Inserted %d / %d rows\n", index, len(rows))
		}
		row["updated_at"] = now()
		err = insertSQL(ctx, db, row)
		if err != nil {
			log.Fatal(err)
		}
		err = insertMongo(ctx, collection, row)
		if err != nil {
			log.Fatal(err)
		}
	}
	fmt.Println("Loaded", len(rows), "rows")
}

// insert or overwrite in postgres
func insertSQL(ctx context.Context, db *sql.DB, row Row) error {
	placeholders := []string{}
	values := []any{}
	updates := []string{}
	for position, column := range sqlColumns {
		placeholders = append(placeholders, fmt.Sprintf("$%d", position+1))
		value, err := toValue(column, row[column])
		if err != nil {
			return err
		}
		values = append(values, value)
		if column != keyColumn {
			updates = append(updates, column+" = EXCLUDED."+column)
		}
	}
	query := "INSERT INTO sales (" + strings.Join(sqlColumns, ", ") + ") VALUES (" +
		strings.Join(placeholders, ", ") + ") ON CONFLICT (transaction_id) DO UPDATE SET " +
		strings.Join(updates, ", ")
	_, err := db.ExecContext(ctx, query, values...)
	return err
}

// insert or overwrite in mongo
func insertMongo(ctx context.Context, collection *mongo.Collection, row Row) error {
	document := bson.M{"_id": row[keyColumn]}
	for _, column := range mongoColumns {
		value, err := toValue(column, row[column])
		if err != nil {
			return err
		}
		document[column] = value
	}
	_, err := collection.ReplaceOne(ctx, bson.M{"_id": row[keyColumn]}, document, options.Replace().SetUpsert(true))
	return err
}

// ids where any of the columns has the term
func searchSQL(ctx context.Context, db *sql.DB, term string, columns []string) []string {
	conditions := []string{}
	for _, column := range columns {
		// ::text so numbers and dates work too
		conditions = append(conditions, column+"::text ILIKE $1")
	}
	query := "SELECT transaction_id FROM sales WHERE " +
		strings.Join(conditions, " OR ") + " ORDER BY transaction_id"
	rows, err := db.QueryContext(ctx, query, "%"+term+"%")
	if err != nil {
		log.Println("postgres:", err)
		return nil
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var id string
		err = rows.Scan(&id)
		if err != nil {
			log.Println("scan:", err)
			continue
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	if err != nil {
		log.Println("postgres:", err)
		return nil
	}
	return ids
}

// ids where any of the fields has the term
func searchMongo(ctx context.Context, collection *mongo.Collection, term string, columns []string) []string {
	conditions := []bson.M{}
	for _, column := range columns {
		// $toString so numbers and dates work too. "i" = ignore case
		match := bson.M{"$regexMatch": bson.M{
			"input":   bson.M{"$toString": "$" + column},
			"regex":   regexp.QuoteMeta(term),
			"options": "i",
		}}
		conditions = append(conditions, bson.M{"$expr": match})
	}
	findOptions := options.Find().SetProjection(bson.M{"_id": 1}).SetSort(bson.M{"_id": 1})
	cursor, err := collection.Find(ctx, bson.M{"$or": conditions}, findOptions)
	if err != nil {
		log.Println("mongo:", err)
		return nil
	}
	var documents []Row
	err = cursor.All(ctx, &documents)
	if err != nil {
		log.Println("mongo:", err)
		return nil
	}
	ids := []string{}
	for _, document := range documents {
		ids = append(ids, document["_id"])
	}
	return ids
}

// which columns of which db the choice searches
//
//	all:       everything in both dbs (a row can match in either)
//	sql:       only the sql only columns
//	mongo:     only the mongo only columns
//	both:      only the shared columns, and the row must match in both dbs
//	sqlboth:   the sql only and shared columns, in postgres
//	mongoboth: the mongo only and shared columns, in mongo
func searchIDs(ctx context.Context, db *sql.DB, collection *mongo.Collection, term string, choice string) []string {
	switch choice {
	case "sql":
		return searchSQL(ctx, db, term, sqlOnlyColumns)
	case "mongo":
		return searchMongo(ctx, collection, term, mongoOnlyColumns)
	case "sqlboth":
		return searchSQL(ctx, db, term, sqlDataColumns)
	case "mongoboth":
		return searchMongo(ctx, collection, term, mongoDataColumns)
	case "both":
		sqlIDs := searchSQL(ctx, db, term, bothColumns)
		inMongo := map[string]bool{}
		for _, id := range searchMongo(ctx, collection, term, bothColumns) {
			inMongo[id] = true
		}
		return slices.DeleteFunc(sqlIDs, func(id string) bool { return !inMongo[id] })
	}
	ids := slices.Concat(
		searchSQL(ctx, db, term, sqlDataColumns),
		searchMongo(ctx, collection, term, mongoDataColumns))
	slices.Sort(ids)
	return slices.Compact(ids)
}

// one row from postgres. ::text so we get text back
func getSQLRow(ctx context.Context, db *sql.DB, id string) (Row, bool) {
	textColumns := []string{}
	for _, column := range sqlColumns {
		textColumns = append(textColumns, column+"::text")
	}
	query := "SELECT " + strings.Join(textColumns, ", ") + " FROM sales WHERE transaction_id = $1"

	// NULL becomes empty text
	values := make([]sql.NullString, len(sqlColumns))
	destinations := []any{}
	for position := range values {
		destinations = append(destinations, &values[position])
	}
	err := db.QueryRowContext(ctx, query, id).Scan(destinations...)
	if err == sql.ErrNoRows {
		return nil, false
	}
	if err != nil {
		log.Println("postgres:", err)
		return nil, false
	}
	row := Row{}
	for position, column := range sqlColumns {
		row[column] = values[position].String
	}
	return row, true
}

// one row from mongo
func getMongoRow(ctx context.Context, collection *mongo.Collection, id string) (Row, bool) {
	var document bson.M
	err := collection.FindOne(ctx, bson.M{"_id": id}).Decode(&document)
	if err == mongo.ErrNoDocuments {
		return nil, false
	}
	if err != nil {
		log.Println("mongo:", err)
		return nil, false
	}
	row := Row{}
	for name, value := range document {
		row[name] = toText(value)
	}
	return row, true
}
