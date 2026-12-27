-- Persist individual GitHub status check / CheckRun items per PR so the Review UI can show exact failing/running/passed checks and direct log links.
ALTER TABLE pr_reviews ADD COLUMN ci_checks_json TEXT NOT NULL DEFAULT '[]';
