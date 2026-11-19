package main

import (
	"context"
	"database/sql"
	"log"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// editable columns only
func canUpdate(field string) bool {
	if field == keyColumn || field == "updated_at" {
		return false
	}
	for _, c := range columns {
		if c == field {
			return true
		}
	}
	return false
}

func updateSQL(ctx context.Context, db *sql.DB, id string, field string, value string, stamp string) bool {
	// field checked already
	query := "UPDATE dictionary SET " + field + " = $1, updated_at = $2 WHERE column_name = $3"
	res, err := db.ExecContext(ctx, query, value, stamp, id)
	if err != nil {
		log.Println("postgres:", err)
		return false
	}
	n, _ := res.RowsAffected()
	return n > 0
}

func updateMongo(ctx context.Context, coll *mongo.Collection, id string, field string, value string, stamp string) bool {
	changes := bson.M{field: value, "updated_at": stamp}
	res, err := coll.UpdateOne(ctx, bson.M{"_id": id}, bson.M{"$set": changes})
	if err != nil {
		log.Println("mongo:", err)
		return false
	}
	return res.MatchedCount > 0
}

// update one db, replicate the rest
func updateRow(ctx context.Context, db *sql.DB, coll *mongo.Collection, id string, field string, value string) {
	if !canUpdate(field) {
		log.Println("can't update field:", field)
		return
	}
	stamp := now()

	found := updateSQL(ctx, db, id, field, value, stamp)
	if !found {
		found = updateMongo(ctx, coll, id, field, value, stamp)
	}
	if !found {
		log.Println("no such row:", id)
		return
	}
	replicate(ctx, db, coll, id)
}

// newer updated_at wins
func replicate(ctx context.Context, db *sql.DB, coll *mongo.Collection, id string) {
	sqlRow, inSQL := getSQLRow(ctx, db, id)
	mongoRow, inMongo := getMongoRow(ctx, coll, id)
	if !inSQL || !inMongo {
		return
	}

	if sqlRow["updated_at"] > mongoRow["updated_at"] {
		err := insertMongo(ctx, coll, sqlRow)
		if err != nil {
			log.Println("replicate to mongo:", err)
		}
	} else if mongoRow["updated_at"] > sqlRow["updated_at"] {
		err := insertSQL(ctx, db, mongoRow)
		if err != nil {
			log.Println("replicate to postgres:", err)
		}
	}
}
