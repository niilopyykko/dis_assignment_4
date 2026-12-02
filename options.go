package main

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"slices"
	"strconv"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// a column with this many different values or fewer gets a dropdown in the edit form
const maxOptions = 30

// a text column with more values than that, up to this many, gets autocomplete.
// the site runs on localhost, so long lists are fine
const maxSuggestions = 20000

// column -> the values it has in the data
var columnOptions = map[string][]string{}

// column -> values to suggest while typing
var suggestions = map[string][]string{}

// looks up the values of every column once, when the server starts
func loadOptions(ctx context.Context, db *sql.DB, collection *mongo.Collection) {
	// shared and sql only columns are in postgres. dates and times get a picker instead
	for _, column := range sqlDataColumns {
		if column == keyColumn || columnType[column] == "date" || columnType[column] == "time" {
			continue
		}
		// one more than the maximum is enough to know there are too many.
		// only text columns can get suggestions, so other columns need fewer
		limit := maxOptions + 1
		if columnType[column] == "" {
			limit = maxSuggestions + 1
		}
		query := fmt.Sprintf("SELECT DISTINCT COALESCE(%s::text, '') FROM sales LIMIT %d", column, limit)
		rows, err := db.QueryContext(ctx, query)
		if err != nil {
			log.Println("postgres:", err)
			continue
		}
		values := []string{}
		for rows.Next() {
			var value string
			err = rows.Scan(&value)
			if err == nil {
				values = append(values, value)
			}
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			// half a list would leave out real values, so this column gets no dropdown
			log.Println("postgres:", err)
			continue
		}
		rememberValues(column, values)
		if verbose {
			fmt.Println("  postgres column done:", column)
		}
	}

	for _, column := range mongoOnlyColumns {
		var found []any
		err := collection.Distinct(ctx, column, bson.M{}).Decode(&found)
		if err != nil {
			log.Println("mongo:", err)
			continue
		}
		values := []string{}
		for _, value := range found {
			values = append(values, toText(value))
		}
		rememberValues(column, values)
		if verbose {
			fmt.Println("  mongo column done:", column)
		}
	}
}

// stores the lists in postgres so the server does not have to work them out again
func saveOptions(ctx context.Context, db *sql.DB) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		log.Fatal(err)
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, "DELETE FROM option_cache")
	if err != nil {
		log.Fatal(err)
	}
	for kind, lists := range map[string]map[string][]string{"options": columnOptions, "suggestions": suggestions} {
		for column, values := range lists {
			encoded, _ := json.Marshal(values)
			_, err = tx.ExecContext(ctx, "INSERT INTO option_cache (column_name, kind, vals) VALUES ($1, $2, $3)", column, kind, encoded)
			if err != nil {
				log.Fatal(err)
			}
		}
	}
	err = tx.Commit()
	if err != nil {
		log.Fatal(err)
	}
}

// reads the saved lists. false if there are none yet
func readOptions(ctx context.Context, db *sql.DB) bool {
	rows, err := db.QueryContext(ctx, "SELECT column_name, kind, vals FROM option_cache")
	if err != nil {
		log.Fatal(err)
	}
	defer rows.Close()
	found := false
	for rows.Next() {
		var column, kind string
		var encoded []byte
		err = rows.Scan(&column, &kind, &encoded)
		if err != nil {
			log.Fatal(err)
		}
		values := []string{}
		err = json.Unmarshal(encoded, &values)
		if err != nil {
			log.Fatal(err)
		}
		if kind == "options" {
			columnOptions[column] = values
		} else {
			suggestions[column] = values
		}
		found = true
	}
	return found && rows.Err() == nil
}

// few values: a dropdown. text with many values: autocomplete. numbers are sorted as numbers
func rememberValues(column string, values []string) {
	slices.SortFunc(values, func(first string, second string) int {
		firstNumber, firstError := strconv.ParseFloat(first, 64)
		secondNumber, secondError := strconv.ParseFloat(second, 64)
		if firstError == nil && secondError == nil {
			return cmp.Compare(firstNumber, secondNumber)
		}
		return cmp.Compare(first, second)
	})
	values = slices.Compact(values)
	if len(values) > maxSuggestions {
		return
	}
	if len(values) > 1 && len(values) <= maxOptions {
		columnOptions[column] = values
		return
	}
	if columnType[column] == "" {
		// no empty suggestion
		suggestions[column] = slices.DeleteFunc(values, func(value string) bool { return value == "" })
	}
}

// what kind of input a column gets in the edit form
func inputFor(column string) (kind string, step string) {
	if len(columnOptions[column]) > 0 {
		return "select", ""
	}
	switch columnType[column] {
	case "date":
		return "date", ""
	case "time":
		return "time", "1"
	case "int":
		return "number", "1"
	case "float":
		return "number", "0.01"
	}
	return "text", ""
}
