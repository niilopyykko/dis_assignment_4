package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// columns with a small set of words, so one word should have one spelling
var categoryColumns = []string{
	"customer_gender", "customer_segment", "sales_channel", "country", "region", "city",
	"product_category", "product_subcategory", "payment_method", "order_status",
	"shipping_method", "return_reason",
}

// fixes the rows in place and prints what changed
func cleanRows(rows []Row) {
	trimmed := trimSpaces(rows)
	respelled := unifySpelling(rows)
	filled := fillProductNames(rows)
	fmt.Println("Cleaned:", trimmed, "values trimmed,", respelled, "spellings unified,", filled, "product names filled")
	reportSuspicious(rows)
}

// no spaces at the ends or doubled in the middle
func trimSpaces(rows []Row) int {
	changed := 0
	for _, row := range rows {
		for column, value := range row {
			tidy := strings.Join(strings.Fields(value), " ")
			if tidy != value {
				row[column] = tidy
				changed++
			}
		}
	}
	return changed
}

// same word if only case, spaces or hyphens differ
func wordKey(text string) string {
	withoutSeparators := strings.NewReplacer(" ", "", "-", "").Replace(text)
	return strings.ToLower(withoutSeparators)
}

// "male" and "Male" become the spelling that most rows use
func unifySpelling(rows []Row) int {
	changed := 0
	for _, column := range categoryColumns {
		// lowercase word -> spelling -> how many rows use it
		spellings := map[string]map[string]int{}
		for _, row := range rows {
			word := wordKey(row[column])
			if spellings[word] == nil {
				spellings[word] = map[string]int{}
			}
			spellings[word][row[column]]++
		}

		// pick the most common spelling. on a tie the alphabetically first
		best := map[string]string{}
		for word, counts := range spellings {
			for spelling, count := range counts {
				current, found := best[word]
				if !found || count > counts[current] || (count == counts[current] && spelling < current) {
					best[word] = spelling
				}
			}
		}

		for _, row := range rows {
			common := best[wordKey(row[column])]
			if row[column] != common {
				row[column] = common
				changed++
			}
		}
	}
	return changed
}

// a product id always has the same name, so a blank name can be copied
func fillProductNames(rows []Row) int {
	names := map[string]string{}
	for _, row := range rows {
		if row["product_name"] != "" {
			names[row["product_id"]] = row["product_name"]
		}
	}
	filled := 0
	for _, row := range rows {
		name, known := names[row["product_id"]]
		if row["product_name"] == "" && known {
			row["product_name"] = name
			filled++
		}
	}
	return filled
}

// these look wrong but we can't know the right value, so they stay as they are
func reportSuspicious(rows []Row) {
	negativeQuantity := 0
	oddAge := 0
	profitMismatch := 0
	for _, row := range rows {
		quantity, _ := strconv.ParseFloat(row["quantity"], 64)
		if quantity < 0 {
			negativeQuantity++
		}
		if row["customer_age"] != "" {
			age, _ := strconv.ParseFloat(row["customer_age"], 64)
			if age < 10 || age > 100 {
				oddAge++
			}
		}
		sales, _ := strconv.ParseFloat(row["sales_amount"], 64)
		cost, _ := strconv.ParseFloat(row["cost_amount"], 64)
		profit, _ := strconv.ParseFloat(row["profit"], 64)
		if math.Abs(sales-cost-profit) > 0.02 {
			profitMismatch++
		}
	}
	fmt.Println("Left as they are:", negativeQuantity, "negative quantities,",
		oddAge, "ages outside 10-100,", profitMismatch, "rows where profit is not sales minus cost")
}
