package main

import (
	"context"
	"database/sql"
	"encoding/csv"
	"fmt"
	"log"
	"os"
	"regexp"
	"strings"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// column name -> value, all strings
type Row map[string]string

// csv order
var columns = []string{
	"column_name", "description", "data_type", "example_value", "business_meaning", "updated_at",
}

// the column that identifies a row
const keyColumn = "column_name"

// for SELECT
var columnList = strings.Join(columns, ", ")

// searched columns
var searchFields = []string{
	"column_name", "description", "data_type", "example_value", "business_meaning",
}

func main() {
	ctx := context.Background()

	db := connectPostgres(ctx)
	defer db.Close()

	client := connectMongo(ctx)
	defer client.Disconnect(ctx)
	coll := client.Database("assignment_db").Collection("dictionary")

	fmt.Println("Connected to both databases")
	setupSchema(ctx, db)

	// "go run . load" loads the csv
	if len(os.Args) > 1 && os.Args[1] == "load" {
		loadData(ctx, db, coll, csvPath())
		return
	}
	if len(os.Args) > 2 && os.Args[1] == "search" {
		for _, row := range searchAll(ctx, db, coll, os.Args[2]) {
			fmt.Println(row["source"], row["column_name"], row["description"])
		}
		return
	}
	if len(os.Args) > 4 && os.Args[1] == "update" {
		updateRow(ctx, db, coll, os.Args[2], os.Args[3], os.Args[4])
		return
	}
	fmt.Println("usage: go run . load | search <word> | update <column> <field> <value>")
}

// CSV_PATH if set, else the data dictionary
func csvPath() string {
	path := getenv("CSV_PATH", "data/sales_data_dictionary.csv")
	fmt.Println("Using", path)
	return path
}

// creates the table if it's missing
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

func getenv(key string, def string) string {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	return v
}

func connectPostgres(ctx context.Context) *sql.DB {
	dsn := fmt.Sprintf("postgres://%s:%s@localhost:5432/%s?sslmode=disable",
		getenv("POSTGRES_USER", "postgres"),
		getenv("POSTGRES_PASSWORD", ""),
		getenv("POSTGRES_DB", "postgres"))
	db, err := sql.Open("pgx", dsn)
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
	uri := fmt.Sprintf("mongodb://%s:%s@localhost:27017",
		getenv("MONGO_INITDB_ROOT_USERNAME", "root"),
		getenv("MONGO_INITDB_ROOT_PASSWORD", ""))
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		log.Fatal(err)
	}
	err = client.Ping(ctx, nil)
	if err != nil {
		log.Fatal(err)
	}
	return client
}

// fixed length, compares as string
func now() string {
	return time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
}

// i % 3 picks the db
func loadData(ctx context.Context, db *sql.DB, coll *mongo.Collection, csvPath string) {
	f, err := os.Open(csvPath)
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()
	// header row
	records, err := csv.NewReader(f).ReadAll()
	if err != nil {
		log.Fatal(err)
	}
	// every column from the table must be in the csv
	for _, col := range columns {
		if col == "updated_at" {
			continue
		}
		found := false
		for _, h := range records[0] {
			if strings.ToLower(strings.TrimSpace(h)) == col {
				found = true
			}
		}
		if !found {
			log.Fatal("column missing from csv: ", col)
		}
	}
	for i, record := range records[1:] {
		row := Row{}
		for j, col := range records[0] {
			// match table columns
			row[strings.ToLower(strings.TrimSpace(col))] = record[j]
		}
		row["updated_at"] = now()

		// 0 sql, 1 mongo, 2 both
		group := i % 3
		if group == 0 || group == 2 {
			err = insertSQL(ctx, db, row)
			if err != nil {
				log.Fatal(err)
			}
		}
		if group == 1 || group == 2 {
			err = insertMongo(ctx, coll, row)
			if err != nil {
				log.Fatal(err)
			}
		}
	}
}

// upsert
func insertSQL(ctx context.Context, db *sql.DB, row Row) error {
	// $1, $2.. and the update part
	places := []string{}
	args := []any{}
	sets := []string{}
	for i, name := range columns {
		places = append(places, fmt.Sprintf("$%d", i+1))
		args = append(args, row[name])
		if name != keyColumn {
			sets = append(sets, name+" = EXCLUDED."+name)
		}
	}
	query := "INSERT INTO dictionary (" + strings.Join(columns, ", ") + ") VALUES (" +
		strings.Join(places, ", ") + ") ON CONFLICT (column_name) DO UPDATE SET " +
		strings.Join(sets, ", ")
	_, err := db.ExecContext(ctx, query, args...)
	return err
}

// upsert
func insertMongo(ctx context.Context, coll *mongo.Collection, row Row) error {
	row["_id"] = row[keyColumn]
	_, err := coll.ReplaceOne(ctx, bson.M{"_id": row["_id"]}, row, options.Replace().SetUpsert(true))
	return err
}

// rows -> []Row
func scanRows(rows *sql.Rows) []Row {
	result := []Row{}
	for rows.Next() {
		// Scan needs pointers
		vals := make([]string, len(columns))
		dest := []any{}
		for i := range vals {
			dest = append(dest, &vals[i])
		}
		err := rows.Scan(dest...)
		if err != nil {
			log.Println("scan:", err)
			continue
		}
		row := Row{}
		for i, col := range columns {
			row[col] = vals[i]
		}
		result = append(result, row)
	}
	return result
}

// sql
func searchSQL(ctx context.Context, db *sql.DB, term string) []Row {
	conds := []string{}
	for _, f := range searchFields {
		conds = append(conds, f+" ILIKE $1")
	}
	query := "SELECT " + columnList + " FROM dictionary WHERE " +
		strings.Join(conds, " OR ") + " ORDER BY column_name"
	rows, err := db.QueryContext(ctx, query, "%"+term+"%")
	if err != nil {
		log.Println("postgres:", err)
		return nil
	}
	defer rows.Close()
	return scanRows(rows)
}

// mongo
func searchMongo(ctx context.Context, coll *mongo.Collection, term string) []Row {
	conds := []bson.M{}
	for _, f := range searchFields {
		conds = append(conds, bson.M{f: bson.M{"$regex": regexp.QuoteMeta(term), "$options": "i"}})
	}
	// "i" = ignore case
	cursor, err := coll.Find(ctx, bson.M{"$or": conds})
	if err != nil {
		log.Println("mongo:", err)
		return nil
	}
	var result []Row
	err = cursor.All(ctx, &result)
	if err != nil {
		log.Println("mongo:", err)
		return nil
	}
	return result
}

// both dbs, no dupes
func searchAll(ctx context.Context, db *sql.DB, coll *mongo.Collection, term string) []Row {
	result := []Row{}
	// id -> index in result
	position := map[string]int{}

	for _, row := range searchSQL(ctx, db, term) {
		row["source"] = "sql"
		position[row[keyColumn]] = len(result)
		result = append(result, row)
	}
	for _, row := range searchMongo(ctx, coll, term) {
		i, seen := position[row[keyColumn]]
		if seen {
			result[i]["source"] = "both"
		} else {
			row["source"] = "mongo"
			result = append(result, row)
		}
	}
	return result
}

func getSQLRow(ctx context.Context, db *sql.DB, id string) (Row, bool) {
	rows, err := db.QueryContext(ctx, "SELECT "+columnList+" FROM dictionary WHERE column_name = $1", id)
	if err != nil {
		log.Println("postgres:", err)
		return nil, false
	}
	defer rows.Close()
	found := scanRows(rows)
	if len(found) == 0 {
		return nil, false
	}
	return found[0], true
}

func getMongoRow(ctx context.Context, coll *mongo.Collection, id string) (Row, bool) {
	var row Row
	err := coll.FindOne(ctx, bson.M{"_id": id}).Decode(&row)
	if err == mongo.ErrNoDocuments {
		return nil, false
	}
	if err != nil {
		log.Println("mongo:", err)
		return nil, false
	}
	return row, true
}
