# Assignment 4

Go app that keeps the sales CSV in Postgres (SQL) and MongoDB (NoSQL).
A web page lets you search and edit the data. A dropdown picks which part of the data is used (see Data).

Needs Docker and Go. Run the commands from this folder, the app reads `schema.sql` and `templates/` from here.

## Run

1. Start the databases and load the data (the database settings are in `.env`):

   ```
   docker compose up -d
   set -a; source .env; set +a
   go run . load
   ```

2. Start the site at http://localhost:8080:

   ```
   go run .
   ```

## Data

The task says a third of the data goes to NoSQL, a third to SQL and a third to both.
I split the 36 CSV columns in three groups of 12, so each database keeps the kind of data it suits:

- Postgres only: store, product and price columns (numbers, sums)
- Mongo only: customer, delivery and return columns (many empty values)
- both: ids, order date and time, status, channel, country, sales amount

Every row is in both databases, but each database only has its own columns.

The dropdown chooses which of the three parts the search, the list and the panels use:
All, Mongo only, SQL only, Both (only the shared columns), Mongo + Both, SQL + Both.

Rows are matched by `transaction_id`. A search over all data asks both databases.
45 identical duplicate rows in the CSV are skipped.

The CSV is a bit messy, so loading cleans it (see `cleaning.go`): extra spaces are removed, words get one spelling
(`male` / `Male`, `PayPal` / `paypal`, `DebitCard` / `Debit Card`) and a blank product name is copied from the same product id.
Values that look wrong but can't be fixed (negative quantity, age 4, profit that is not sales minus cost) are left as they are and counted when loading.

## Using the page

- Click a column title to sort the whole result by it, click again to flip the direction.
- Click a transaction id to open its edit menu with all its fields. Each field has its own Save button.
- Fields with few values are dropdowns, the date and time have pickers, numbers have number fields.
  `customer_name`, `customer_id` and `order_id` suggest known values while you type.
- Click a product (from Postgres) or a customer (from Mongo) to see a summary of it. Only one panel is open at a time.
- The dropdown limits the search, the list and the panels. A panel that needs a part of the data the choice leaves out is not shown.

## Replication

Each row has an `updated_at` stamp in both databases.
An edit is written to the database that owns the column, then the newer side copies the shared columns to the other.
Opening a row on the page checks this again, so a missed copy gets fixed.

## Files

- `main.go` - columns, loading, search
- `cleaning.go` - fixes the CSV while loading
- `options.go` - dropdown values and autocomplete for the edit form
- `sorting.go` - sorting the list by a column title
- `panels.go` - product and customer panels
- `replication.go` - editing and replication
- `frontend.go` - web server
- `templates/index.html` - the page
- `schema.sql` - Postgres table
- `data/` - the sales CSV (`sales_data_dictionary.csv` is the column description, the app does not use it)
