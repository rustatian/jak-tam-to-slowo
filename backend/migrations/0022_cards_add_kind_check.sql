-- Aurora DSQL adds a check constraint to an existing table only with NOT VALID. New and changed rows are still checked.
-- https://docs.aws.amazon.com/aurora-dsql/latest/userguide/alter-table-syntax-support.html
ALTER TABLE cards ADD CONSTRAINT cards_kind_check CHECK (kind IN ('translation', 'grammar', 'idiom')) NOT VALID;
