CREATE DATABASE `abcd_x_y`;
CREATE USER 'abcd_web'@'localhost' IDENTIFIED VIA mysql_native_password USING '*36BBAE2AE3DA079BA8257A5FA9FA4AA66887D1D6' WITH MAX_USER_CONNECTIONS 30;
GRANT ALL PRIVILEGES ON `abcd\_x\_y`.* TO 'abcd_web'@'localhost';
ALTER USER 'abcd_web'@'localhost' IDENTIFIED VIA mysql_native_password USING '*36BBAE2AE3DA079BA8257A5FA9FA4AA66887D1D6';
ALTER USER 'abcd_web'@'localhost' ACCOUNT LOCK;
ALTER USER 'abcd_web'@'localhost' ACCOUNT UNLOCK;
KILL USER 'abcd_web'@'localhost';
DROP USER IF EXISTS 'abcd_web'@'localhost';
DROP DATABASE IF EXISTS `abcd_x_y`;
