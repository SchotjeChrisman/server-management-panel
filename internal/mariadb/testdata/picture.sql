SELECT 'database', HEX(SCHEMA_NAME) FROM information_schema.SCHEMATA;
SELECT 'user', HEX(User), HEX(Host) FROM mysql.global_priv;
SELECT 'grant', HEX(Db), HEX(User), HEX(Host) FROM mysql.db;
