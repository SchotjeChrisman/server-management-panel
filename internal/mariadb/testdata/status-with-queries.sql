SHOW GLOBAL STATUS WHERE Variable_name IN ('Threads_connected', 'Questions', 'Slow_queries', 'Uptime');
SHOW GLOBAL VARIABLES WHERE Variable_name IN ('max_connections', 'long_query_time');
SELECT 'query', ID, HEX(USER), HEX(COALESCE(DB, '')), TIME, HEX(LEFT(COALESCE(INFO, ''), 200))
  FROM information_schema.PROCESSLIST WHERE COMMAND <> 'Sleep' AND ID <> CONNECTION_ID();
