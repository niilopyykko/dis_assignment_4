package main

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"log"
	"maps"
	"slices"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// a small table for the right side. one row per property: name, value
type Panel struct {
	Title string
	Head  []string
	Rows  [][]string
}

// product data from postgres. the sales total and the dates are shared columns
func productPanel(ctx context.Context, db *sql.DB, productID string, withShared bool) *Panel {
	panel := &Panel{
		Title: "Product " + productID + " (Postgres)",
		Head:  []string{"Property", "Value"},
	}
	query := `SELECT
		COUNT(*)::text,
		MODE() WITHIN GROUP (ORDER BY product_name),
		MODE() WITHIN GROUP (ORDER BY product_category),
		MODE() WITHIN GROUP (ORDER BY product_subcategory),
		COALESCE(SUM(quantity), 0)::text,
		COALESCE(MIN(unit_price)::text, ''), COALESCE(MAX(unit_price)::text, ''), COALESCE(ROUND(AVG(unit_price), 2)::text, ''),
		COALESCE(ROUND(AVG(discount_percentage), 2)::text, ''),
		COALESCE(SUM(cost_amount)::text, ''), COALESCE(SUM(profit)::text, ''),
		COALESCE(SUM(sales_amount)::text, ''), COALESCE(MIN(order_date)::text, ''), COALESCE(MAX(order_date)::text, '')
		FROM sales WHERE product_id = $1`
	var count, name, category, subcategory, unitsSold string
	var lowestPrice, highestPrice, averagePrice, averageDiscount, totalCost, totalProfit string
	var salesTotal, firstOrder, lastOrder string
	err := db.QueryRowContext(ctx, query, productID).Scan(&count, &name, &category, &subcategory, &unitsSold,
		&lowestPrice, &highestPrice, &averagePrice, &averageDiscount, &totalCost, &totalProfit,
		&salesTotal, &firstOrder, &lastOrder)
	if err != nil {
		log.Println("postgres:", err)
		return panel
	}
	if count == "0" {
		return panel
	}
	panel.Rows = [][]string{
		{"Product id", productID},
		{"Name", name},
		{"Category", category},
		{"Subcategory", subcategory},
		{"Transactions", count},
		{"Units sold", unitsSold},
		{"Unit price (lowest / highest / average)", lowestPrice + " / " + highestPrice + " / " + averagePrice},
		{"Average discount %", averageDiscount},
		{"Total cost", totalCost},
		{"Total profit", totalProfit},
	}
	if withShared {
		panel.Rows = append(panel.Rows,
			[]string{"Sales total", salesTotal},
			[]string{"First order", firstOrder},
			[]string{"Last order", lastOrder})
	}
	return panel
}

// all the data of one customer
type customerSummary struct {
	Name            string   `bson:"name"`
	Age             any      `bson:"age"`
	Gender          string   `bson:"gender"`
	Count           int      `bson:"count"`
	Total           float64  `bson:"total"`
	AverageRating   any      `bson:"averageRating"`
	AverageDelivery any      `bson:"averageDelivery"`
	Returns         int      `bson:"returns"`
	FirstOrder      any      `bson:"firstOrder"`
	LastOrder       any      `bson:"lastOrder"`
	Segments        []string `bson:"segments"`
	Payments        []string `bson:"payments"`
	Shippings       []string `bson:"shippings"`
}

// "Consumer 4, Returning Customer 2". most used first
func countText(values []string) string {
	counts := map[string]int{}
	for _, value := range values {
		if value != "" {
			counts[value]++
		}
	}
	names := slices.Collect(maps.Keys(counts))
	slices.SortFunc(names, func(first string, second string) int {
		return cmp.Or(cmp.Compare(counts[second], counts[first]), cmp.Compare(first, second))
	})
	parts := []string{}
	for _, name := range names {
		parts = append(parts, fmt.Sprintf("%s %d", name, counts[name]))
	}
	return strings.Join(parts, ", ")
}

// customer data from mongo. the segment changes per transaction. sales total and dates are shared columns
func customerPanel(ctx context.Context, collection *mongo.Collection, customerID string, withShared bool) *Panel {
	panel := &Panel{
		Title: "Customer " + customerID + " (Mongo)",
		Head:  []string{"Property", "Value"},
	}
	pipeline := []bson.M{
		{"$match": bson.M{"customer_id": customerID}},
		{"$group": bson.M{
			"_id":             nil,
			"name":            bson.M{"$first": "$customer_name"},
			"age":             bson.M{"$first": "$customer_age"},
			"gender":          bson.M{"$first": "$customer_gender"},
			"count":           bson.M{"$sum": 1},
			"total":           bson.M{"$sum": "$sales_amount"},
			"averageRating":   bson.M{"$avg": "$customer_rating"},
			"averageDelivery": bson.M{"$avg": "$delivery_days"},
			"returns":         bson.M{"$sum": bson.M{"$cond": bson.A{bson.M{"$eq": bson.A{"$return_flag", "Yes"}}, 1, 0}}},
			"firstOrder":      bson.M{"$min": "$order_date"},
			"lastOrder":       bson.M{"$max": "$order_date"},
			"segments":        bson.M{"$push": "$customer_segment"},
			"payments":        bson.M{"$push": "$payment_method"},
			"shippings":       bson.M{"$push": "$shipping_method"},
		}},
	}
	cursor, err := collection.Aggregate(ctx, pipeline)
	if err != nil {
		log.Println("mongo:", err)
		return panel
	}
	var summaries []customerSummary
	err = cursor.All(ctx, &summaries)
	if err != nil {
		log.Println("mongo:", err)
		return panel
	}
	for _, summary := range summaries {
		panel.Rows = [][]string{
			{"Customer id", customerID},
			{"Name", summary.Name},
			{"Age", toText(summary.Age)},
			{"Gender", summary.Gender},
			{"Transactions", toText(int64(summary.Count))},
			{"Segment per transaction", countText(summary.Segments)},
			{"Average rating", toText(summary.AverageRating)},
			{"Returned orders", toText(int64(summary.Returns))},
			{"Average delivery days", toText(summary.AverageDelivery)},
			{"Payment methods", countText(summary.Payments)},
			{"Shipping methods", countText(summary.Shippings)},
		}
		if withShared {
			panel.Rows = append(panel.Rows,
				[]string{"Sales total", toText(summary.Total)},
				[]string{"First order", toText(summary.FirstOrder)},
				[]string{"Last order", toText(summary.LastOrder)})
		}
	}
	return panel
}
