-- every column is TEXT on purpose, keeps both databases the same
CREATE TABLE IF NOT EXISTS dictionary (
    column_name       TEXT PRIMARY KEY,
    description       TEXT,
    data_type         TEXT,
    example_value     TEXT,
    business_meaning  TEXT,
    updated_at        TEXT
);
