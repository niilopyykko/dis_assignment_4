# Assignment 4

Go app that stores the sales CSV in Postgres (SQL) and MongoDB (NoSQL), with a web page to search and edit it.
Needs Docker. Run the commands in this folder.

## Run

```
docker compose up
```

This starts both databases and the app, and prints all their logs. The first start loads the data, which takes 1-5 minutes.

Open http://localhost:8080 once the log says so. Ctrl+C stops everything.

- `docker compose run --rm app load -v` loads the CSV again and overwrites edits
- `docker compose down -v` also deletes the stored data

## Data

The 36 columns are split in three groups of 12:

- SQL only: store, product and price columns
- Mongo only: customer, delivery and return columns
- both: ids, order date and time, status, channel, country, sales amount

Rows are matched by `transaction_id`. The dropdown on the page picks which groups are searched and shown:
All, Mongo only, SQL only, Both, Mongo + Both, SQL + Both.

Loading skips 45 identical duplicate rows and cleans the CSV (`cleaning.go`): extra spaces, different spellings of the same word (`male` / `Male`) and blank product names.
Odd values it cannot fix (negative quantity, age 4) are left as they are.

## Replication

Every row has an `updated_at` stamp in both databases. An edit goes to the database that owns the column,
then the newer side copies the shared columns to the other. Opening a row checks this again, so a missed copy is fixed.

## Files

- `main.go` - columns, loading, search
- `cleaning.go` - cleans the CSV when loading
- `replication.go` - editing and replication
- `frontend.go`, `sorting.go`, `panels.go`, `options.go` - the web page
- `templates/index.html` - the page
- `schema.sql` - Postgres table
