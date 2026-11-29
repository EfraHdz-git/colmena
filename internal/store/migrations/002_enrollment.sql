-- Enrollment from SEP (SIGED): per source record (one CCT) and summed per account.
ALTER TABLE accounts ADD students INT NULL;
ALTER TABLE source_records ADD students INT NULL;
