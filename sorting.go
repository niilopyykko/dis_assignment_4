package main

import (
	"cmp"
	"context"
	"database/sql"
	"log"
	"slices"
	"strconv"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// the list columns that can be sorted: header name and database column
type SortColumn struct {
	Label  string
	Column string
}

var sortColumns = []SortColumn{
	{"Transaction", "transaction_id"},
	{"Date", "order_date"},
	{"Country", "country"},
	{"Amount", "sales_amount"},
	{"Product (SQL)", "product_name"},
	{"Customer (Mongo)", "customer_name"},
}

// can the list be sorted by this column with this choice? the id is always shown
func canSortBy(column string, choice string) bool {
	if column == keyColumn {
		return true
	}
	isListColumn := slices.ContainsFunc(sortColumns, func(sortColumn SortColumn) bool { return sortColumn.Column == column })
	return isListColumn && visibleColumn(column, choice)
}

// id -> value of one column, for all rows. shared columns come from the database the choice reads
func columnValues(ctx context.Context, db *sql.DB, collection *mongo.Collection, column string, choice string) map[string]string {
	values := map[string]string{}
	usesSQL, _ := usesDatabases(choice)
	if whereIs(column) == "mongo" || (whereIs(column) == "both" && !usesSQL) {
		// only the id and the one field
		findOptions := options.Find().SetProjection(bson.M{column: 1})
		cursor, err := collection.Find(ctx, bson.M{}, findOptions)
		if err != nil {
			log.Println("mongo:", err)
			return values
		}
		var documents []bson.M
		err = cursor.All(ctx, &documents)
		if err != nil {
			log.Println("mongo:", err)
			return values
		}
		for _, document := range documents {
			values[toText(document["_id"])] = toText(document[column])
		}
		return values
	}
	rows, err := db.QueryContext(ctx, "SELECT transaction_id, COALESCE("+column+"::text, '') FROM sales")
	if err != nil {
		log.Println("postgres:", err)
		return values
	}
	defer rows.Close()
	for rows.Next() {
		var id, value string
		err = rows.Scan(&id, &value)
		if err == nil {
			values[id] = value
		}
	}
	// a half read column would sort wrongly, so give nothing. the list falls back to id order
	err = rows.Err()
	if err != nil {
		log.Println("postgres:", err)
		return map[string]string{}
	}
	return values
}

// numbers as numbers, text without caring about case
func compareValues(column string, first string, second string) int {
	kind := columnType[column]
	if kind == "int" || kind == "float" {
		firstNumber, _ := strconv.ParseFloat(first, 64)
		secondNumber, _ := strconv.ParseFloat(second, 64)
		return cmp.Compare(firstNumber, secondNumber)
	}
	return cmp.Compare(strings.ToLower(first), strings.ToLower(second))
}

// sorts all the found ids by one column. empty values go last, ties are in id order
func sortIDs(ctx context.Context, db *sql.DB, collection *mongo.Collection, ids []string, column string, descending bool, choice string) []string {
	values := columnValues(ctx, db, collection, column, choice)
	slices.SortStableFunc(ids, func(first string, second string) int {
		firstValue, secondValue := values[first], values[second]
		if (firstValue == "") != (secondValue == "") {
			if firstValue == "" {
				return 1
			}
			return -1
		}
		result := compareValues(column, firstValue, secondValue)
		if descending {
			result = -result
		}
		return cmp.Or(result, cmp.Compare(first, second))
	})
	return ids
}
