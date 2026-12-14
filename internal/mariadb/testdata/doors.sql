SELECT 'hash', HEX(User), HEX(Host), HEX(IFNULL(JSON_VALUE(Priv, '$.plugin'), '')), HEX(IFNULL(JSON_VALUE(Priv, '$.authentication_string'), '')) FROM mysql.global_priv;
ALTER USER 'abcd_web'@'localhost' IDENTIFIED VIA mysql_native_password USING '*36BBAE2AE3DA079BA8257A5FA9FA4AA66887D1D6' OR unix_socket AS 'abcd';
ALTER USER 'abcd_web'@'localhost' IDENTIFIED VIA mysql_native_password USING '*36BBAE2AE3DA079BA8257A5FA9FA4AA66887D1D6';
