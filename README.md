# Assignment 4

Small Go app that keeps the CSV data in two databases, Postgres (SQL) and MongoDB (NoSQL).

The CSV rows are split in three: 1/3 only in SQL, 1/3 only in Mongo, 1/3 in both.
There is a web page for searching (SQL, Mongo or both) and editing rows.
Edits are replicated between the databases for rows that exist in both.

## Run

1. Make a `.env` file:

   ```
   POSTGRES_USER=...
   POSTGRES_PASSWORD=...
   POSTGRES_DB=...
   MONGO_INITDB_ROOT_USERNAME=...
   MONGO_INITDB_ROOT_PASSWORD=...
   ```

2. Start the databases:

   ```
   docker compose up -d
   ```

3. Load the data (the table is created automatically):

   ```
   set -a; source .env; set +a
   go run . load
   ```

4. Start the site and open http://localhost:8080:

   ```
   go run .
   ```

## Which CSV

`go run . load` reads `data/sales_data_dictionary.csv` (or the file in `CSV_PATH`, e.g. `CSV_PATH=data/other.csv go run . load`).
Each row of that file is one record (column name, description, data type, example value, business meaning).
36 rows, so 12 go only to SQL, 12 only to Mongo and 12 to both.

If you use another CSV, change the columns in `main.go` and `schema.sql` to match it.
Loading again overwrites rows, it doesn't duplicate them.

## Files

- `main.go` - startup, loading the CSV, inserts, search
- `replication.go` - editing a row and replicating it
- `frontend.go` - web server and handlers
- `templates/index.html` - the page
- `schema.sql` - Postgres table

## Replication

A change is written to one database (Postgres first, Mongo if the row isn't there).
Then, if the row is in both, the one with the newer `updated_at` overwrites the other.
