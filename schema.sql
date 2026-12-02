-- postgres part of the data: shared columns + sql only columns
-- empty csv value = NULL
CREATE TABLE IF NOT EXISTS sales (
    -- shared with mongo
    transaction_id       TEXT PRIMARY KEY,
    order_id             TEXT,
    customer_id          TEXT,
    product_id           TEXT,
    store_id             TEXT,
    order_date           DATE,
    order_time           TIME,
    order_year           INTEGER,
    order_status         TEXT,
    sales_channel        TEXT,
    country              TEXT,
    sales_amount         NUMERIC(12,2),
    -- only here
    store_name           TEXT,
    region               TEXT,
    city                 TEXT,
    product_name         TEXT,
    product_category     TEXT,
    product_subcategory  TEXT,
    quantity             INTEGER,
    unit_price           NUMERIC(12,2),
    discount_percentage  NUMERIC(5,2),
    cost_amount          NUMERIC(12,2),
    profit               NUMERIC(12,2),
    inventory_level      INTEGER,
    -- version for replication. text on purpose, same length so compare works
    updated_at           TEXT
);


-- dropdown values and suggestions, worked out once by "go run . load"
CREATE TABLE IF NOT EXISTS option_cache (
    column_name TEXT PRIMARY KEY,
    kind        TEXT NOT NULL, -- "options" or "suggestions"
    vals        JSONB NOT NULL
);
