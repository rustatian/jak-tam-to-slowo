-- Drop the old card kind check constraint in its own transaction because Aurora DSQL allows one DDL statement per transaction.
ALTER TABLE cards DROP CONSTRAINT cards_kind_check;
