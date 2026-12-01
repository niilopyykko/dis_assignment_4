package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// can user edit this column? all but the id
func canUpdate(column string) bool {
	return column != keyColumn && slices.Contains(allColumns, column)
}

// set one field in postgres. value already has right type
func updateSQL(ctx context.Context, db *sql.DB, id string, column string, value any, stamp string) bool {
	query := "UPDATE sales SET " + column + " = $1, updated_at = $2 WHERE transaction_id = $3"
	result, err := db.ExecContext(ctx, query, value, stamp, id)
	if err != nil {
		log.Println("postgres:", err)
		return false
	}
	rowsChanged, _ := result.RowsAffected()
	return rowsChanged > 0
}

// set one field in mongo
func updateMongo(ctx context.Context, collection *mongo.Collection, id string, column string, value any, stamp string) bool {
	changes := bson.M{column: value, "updated_at": stamp}
	result, err := collection.UpdateOne(ctx, bson.M{"_id": id}, bson.M{"$set": changes})
	if err != nil {
		log.Println("mongo:", err)
		return false
	}
	return result.MatchedCount > 0
}

// edit a field. write to the db that owns it, then replicate
func updateRow(ctx context.Context, db *sql.DB, collection *mongo.Collection, id string, column string, text string) error {
	if !canUpdate(column) {
		return errors.New("can't update field: " + column)
	}
	// check type first, so bad input writes nothing
	value, err := toValue(column, text)
	if err != nil {
		return err
	}
	stamp := now()

	owner := whereIs(column)
	done := false
	if owner == "sql" || owner == "both" {
		done = updateSQL(ctx, db, id, column, value, stamp)
	}
	// shared field and postgres failed: try mongo
	if owner == "mongo" || (owner == "both" && !done) {
		done = updateMongo(ctx, collection, id, column, value, stamp)
	}
	if !done {
		return errors.New("update failed, no such row or database down: " + id)
	}
	replicate(ctx, db, collection, id)
	return nil
}

// newer side copies shared columns to older side
func replicate(ctx context.Context, db *sql.DB, collection *mongo.Collection, id string) {
	sqlRow, inSQL := getSQLRow(ctx, db, id)
	mongoRow, inMongo := getMongoRow(ctx, collection, id)
	if !inSQL || !inMongo {
		return
	}

	if sqlRow["updated_at"] > mongoRow["updated_at"] {
		err := copyToMongo(ctx, collection, sqlRow)
		if err != nil {
			log.Println("replicate to mongo:", err)
		}
	} else if mongoRow["updated_at"] > sqlRow["updated_at"] {
		err := copyToSQL(ctx, db, mongoRow)
		if err != nil {
			log.Println("replicate to postgres:", err)
		}
	}
}

// shared columns + updated_at into mongo
func copyToMongo(ctx context.Context, collection *mongo.Collection, row Row) error {
	changes := bson.M{}
	for _, column := range slices.Concat(bothColumns, []string{"updated_at"}) {
		value, err := toValue(column, row[column])
		if err != nil {
			return err
		}
		changes[column] = value
	}
	_, err := collection.UpdateOne(ctx, bson.M{"_id": row[keyColumn]}, bson.M{"$set": changes})
	return err
}

// shared columns + updated_at into postgres
func copyToSQL(ctx context.Context, db *sql.DB, row Row) error {
	updates := []string{}
	values := []any{}
	for position, column := range slices.Concat(bothColumns, []string{"updated_at"}) {
		value, err := toValue(column, row[column])
		if err != nil {
			return err
		}
		updates = append(updates, fmt.Sprintf("%s = $%d", column, position+1))
		values = append(values, value)
	}
	values = append(values, row[keyColumn])
	query := fmt.Sprintf("UPDATE sales SET %s WHERE transaction_id = $%d", strings.Join(updates, ", "), len(values))
	_, err := db.ExecContext(ctx, query, values...)
	return err
}
