# Testing

Integration tests are skipped unless these variables are set:

- `NARADA4D_TEST_MYSQL_URL` is the URL of a MySQL server
  whose user is allowed to create and drop databases
  with names starting with the database name from this URL.
- `NARADA4D_TEST_POSTGRES_URL` is the URL of a PostgreSQL server
  whose user is allowed to create databases.

Each of them enables only the tests which use its server.

To run them with MySQL and PostgreSQL from `docker-compose.yml`:

1. Install [mise](https://mise.jdx.dev/getting-started.html).
2. Add `mise.local.toml` to your global git ignore (by default it is `~/.config/git/ignore`),
   because this file contains only your own settings.
3. Create `mise.local.toml` with any free ports:

   ```toml
   [env]
   _narada4d_mysql_addr_port = '13306'
   _narada4d_postgres_addr_port = '15432'
   NARADA4D_TEST_MYSQL_URL = 'mysql://{{env._narada4d_mysql_auth_login}}:{{env._narada4d_mysql_auth_pass}}@127.0.0.1:{{env._narada4d_mysql_addr_port}}/{{env._narada4d_mysql_db_name}}'
   NARADA4D_TEST_POSTGRES_URL = 'postgres://{{env._narada4d_postgres_auth_login}}:{{env._narada4d_postgres_auth_pass}}@127.0.0.1:{{env._narada4d_postgres_addr_port}}/{{env._narada4d_postgres_db_name}}?sslmode=disable'
   ```

4. Start the servers:

   ```bash
   mise x -- docker compose up -d
   ```
