# Database

Beth Studio includes a built-in database client, in its own window called **Banco de dados** (Database). It connects to PostgreSQL, MySQL, SQL Server and SQLite, shows the object tree, opens tables, runs SQL with autocomplete and keeps your queries.

Supported databases: **PostgreSQL**, **MySQL**, **SQL Server** and **SQLite**. Redis, MongoDB and Oracle are not supported.

## How to use

### Open the database window

1. In the Studio, click the **Banco de dados** button (it sits on the left panel row, below "Beth Studio"; with the panel collapsed, it moves to the tab bar).
2. The **Banco de dados** window opens on the taskbar. If it is already open, the button just brings it to the front.
3. To change colors, click the window's palette button. The theme list is the same as for terminals (search, light/dark filters and filter by source). Hovering shows a preview without saving. Click a theme to apply it; click outside the panel to close it. See [Themes and fonts](Themes-and-fonts).

> Suggested screenshot: "Banco de dados" window with the tree on the left and a table open.

### Create a connection

1. Click **Nova conexão** (New connection).
2. Choose the **Tipo de banco** (Database type).
3. Fill in **Nome** (Name, for example `meu_banco`), **Grupo** (Group, optional) and, if you like, the **Cor da etiqueta** (Label color).
4. For PostgreSQL, MySQL and SQL Server, fill in **Servidor** (Server, for example `localhost`), **Porta** (Port), **Usuário** (User), **Banco inicial** (Initial database) and **Senha** (Password). Under **Criptografia (SSL/TLS)** (Encryption), choose the mode.
5. For SQLite, enter the **Arquivo do banco** (Database file, full path). Tick **Criar o arquivo se ele não existir** (Create the file if it does not exist) if you want a new file.
6. Tick **Somente leitura** (Read-only) for important databases (recommended for production).
7. Click **Testar conexão** (Test connection) and then **Salvar** (Save).

To change a connection, use **Editar conexão** (Edit connection). The **Excluir** (Delete) button asks for confirmation. When editing, leaving **Senha** blank keeps the saved password.

> Suggested screenshot: "Nova conexão" dialog filled in with a `localhost` server.

### Browse the tree

1. The tree shows: connection, database, schema and, inside it, the folders **Tables**, **Views**, **Materialized Views** (PostgreSQL only), **Functions** (not in SQLite) and **Queries**.
2. In PostgreSQL and SQL Server, without a **Banco inicial** the tree lists every database the user can access.
3. Filling in **Banco inicial** makes the connection open only that database. In PostgreSQL and SQL Server, the **Selecionar** (Select) button next to the field connects with the form's details and lists the databases for you to pick from.
4. Click a table to open a tab. The **Queries** folder lists the saved queries.

### View and filter a table's data

1. Open the table. The **Dados** (Data) tab shows the rows; the **Estrutura** (Structure) tab shows columns and indexes.
2. Sort by clicking the headers and use **Filtrar…** (Filter…) to filter in the database.
3. Change **Linhas por página** (Rows per page) and use **Próxima** (Next) and **Página anterior** (Previous page) to page through.
4. The row total starts as an estimate. Click **Contar as linhas** (Count rows) to run `COUNT(*)` (it can take a while on large tables).
5. To open a SELECT of the table in the editor, use **Abrir um SELECT desta tabela no editor** (Open a SELECT of this table in the editor).

### Edit a cell

1. Double-click the cell (or select it and press F2).
2. Type the new value. **Enter** saves and **Esc** cancels. The cell menu has an option to write NULL.
3. In the table browser, the change stays pending until **Aplicar** (Apply) (see below).

### Insert, duplicate and delete rows

1. In the table browser (**Dados** tab), click **Nova linha** (New row), **Duplicar** (Duplicate, copies the row without the key) or **Apagar** (Delete). The same commands are in the right-click menu.
2. Edits, new rows and deleted rows stay pending and highlighted. New rows show `+` and `(padrão)` (default) in the columns that will use the database default. Deleted rows appear struck through.
3. Click **Aplicar** to write everything in a single transaction. Each UPDATE or DELETE must hit exactly one row by primary key. If anything fails, nothing is written.
4. Click **Descartar** (Discard) to throw away everything pending.
5. While changes are pending, paging, sorting, filters and reload are on hold.

### Delete many rows

1. Click a row number to mark it. **Shift+click** marks a range. Clicking the `#` header marks all of them.
2. Click **Apagar N** (Delete N). A confirmation opens with the table, the key columns that identify each row and a sample of the rows.
3. From 20 rows up, the confirmation asks you to type the count.
4. On confirmation, the deletion happens right away, in a single transaction. It is committed only if each row matches its key exactly; otherwise nothing is deleted.
5. In SQL editor results this works only for a simple single-table SELECT with the primary key included in the result (no alias or expression). Otherwise the button is disabled and the tooltip says what is missing, for example including `id` in the SELECT.

### Write and run SQL

1. Click **Nova consulta** (New query) to open the **Editor de SQL** (SQL editor).
2. Choose the connection and the database and write the SQL. Autocomplete suggests dialect keywords and the connection's tables, views, columns and schemas.
3. Click **Executar** (Run), or press Ctrl+Enter. With text selected, only the selection runs.
4. Adjust the row limit per result and the maximum time in the fields alongside. When there are more rows, use **Carregar mais** (Load more).
5. Other editor buttons: **Formatar o SQL** (Format SQL), **Plano de execução** (Execution plan, does not change data) and **Localizar e substituir** (Find and replace, Ctrl+F).
6. In the results grid you can resize columns by dragging, copy cells and open a value viewer. Cell editing works on a simple single-table SELECT that includes every primary key column.

> Suggested screenshot: SQL editor with the autocomplete list open and the result below.

### Save queries

1. In the editor, click **Salvar esta consulta com um nome** (Save this query with a name), type the name and choose **Todas as conexões** (All connections, the default) or **Só esta conexão** (This connection only).
2. A query for all connections appears, tagged "todas" (all), in the saved list of any connection and database and in the tree's **Queries** folder.
3. The same name can exist both for all connections and for a single one.
4. Open the list with the **Consultas salvas e histórico** (Saved queries and history) button.

### Use the global history

1. Click the editor's **Histórico geral** (Global history) button (scroll icon).
2. Type in the search box: every term must appear in the SQL, the connection name or the database. Matches are highlighted.
3. Use **Filtrar por conexão** (Filter by connection) and the **só as que deram erro** (errors only) box to narrow the list. The list loads 200 at a time.
4. Click a row to open the SQL on the connection and database where it ran. **Só o SQL** (SQL only) pastes into the current editor without switching connection. You can also copy an entry or remove it from the history.
5. **Limpar tudo** (Clear all) asks for confirmation before deleting.

### Export results

1. With a result on screen, use the **CSV**, **CSV (;)** (opens directly in Excel with Portuguese regional settings), **JSON** and **SQL** (generates `INSERT` for the loaded rows) buttons.
2. **Copiar** (Copy) puts the result, with header, on the clipboard, ready to paste into a spreadsheet.

### Use the database AI assistant

1. Open **Configurações** (Settings) and go to **Banco de dados**.
2. Turn on **Usar um modelo no Banco de dados** (Use a model in the database) and choose the **Provedor** (Provider) and **Modelo** (Model). The key is the same one registered in Provedores de IA (AI providers). See [Agents and voice](Agents-and-voice).
3. In the SQL editor, use the fix-syntax button (wand) or the ask button (question mark). To ask, type in "Pergunta sobre este banco ou este SQL" (Question about this database or this SQL) and click **Perguntar** (Ask).
4. The assistant never runs the SQL it returns. You review it and run it.

## Details and limits

- **Where connections are stored.** In `db-connections.json`, in the Beth Studio data folder (`%APPDATA%\bethstudio`). Passwords are not in that file: they go to the encrypted Windows vault (DPAPI).
- **Queries and history.** Saved queries are in `db-queries.json`. History is in `db-history.jsonl` and keeps the last 5,000 executions (SQL, connection, database, time, duration, rows, error). Only statements that actually ran are recorded.
- **When a cell is not editable.** A read-only connection, a JOIN, a table without a primary key, and columns that do not come straight from the table (such as `nome AS id` or `upper(nome)`) are read-only. In the SQL editor, an edit changes one column and is committed only if exactly one row matches the key.
- **Execution limits.** Default timeout 60 s (maximum 600 s); past that, the query is cancelled. Rows per request: default 1,000, maximum 10,000. With **Carregar mais**, up to 100,000 per result. Each cell shows up to 64 KiB of text (binary: 4 KiB as hex). Submitted SQL can be up to 512 KiB and 200 statements per submission.
- **Export.** Exports only what is already loaded in the grid, within the row limit. The **SQL** button generates `INSERT`, not a database dump.
- **Dialects.** In MySQL, the client-side `DELIMITER` command is not understood. In SQL Server, each batch separated by `GO` is sent whole. According to the internal documentation, only SQLite was tested end to end against a real database when the module was written.
- **Out of scope.** No ER diagram, BI, scheduling, backup folder or server-to-server transfer. The database window does not exist on the phone: there, the database, SSH and files stay in the Studio window ([Phone and remote access](Phone-and-remote-access)).

## Security and what leaves the computer

**Read-only.** Tick **Somente leitura** on a connection (or open Beth Studio in read-only mode, which applies to all of them). Then:

1. Any statement that is not a read is refused before it is sent.
2. What passes runs in a read transaction that is always rolled back. In SQL Server, which has no read-only transaction, the classifier and the rollback apply.
3. SQLite opens the file read-only.

**Confirmations.**

- On normal connections, every statement that changes something (INSERT, UPDATE, DELETE, schema, transactions, SET/USE) opens the **Confirmar alteração no banco** (Confirm database change) dialog with the list of statements. Only the exact confirmed text runs.
- Dangerous statements (DROP, TRUNCATE, UPDATE or DELETE without WHERE) show **Atenção: alteração perigosa** (Warning: dangerous change) and ask you to type `CONFIRMAR`. The **Cancelar** (Cancel) button has focus.
- Deleting many rows has its own confirmation (**Confirmar exclusão de linhas**, Confirm row deletion).
- The classifier does not see side effects inside a SELECT (for example, `nextval`). On a normal connection they run without confirmation; on a read-only connection the read transaction blocks most of them. For production, use **Somente leitura**.

**Passwords.** Kept only in the DPAPI vault, never in the connections file or in API responses. Error messages have the password replaced with `••••`. The log keeps only the connection id, the number of statements, rows and time; it does not keep SQL, values or server errors.

**What leaves the computer.**

- Queries go straight from your computer to the database server you configured. No database data passes through any Beth Studio service.
- Only the **AI assistant** sends anything to an external provider, and only when you use it. It sends the editor's SQL (or the question), the dialect, and the names of schemas, tables and columns (with types and a primary-key marker). It does not send table rows or passwords.
- If the assistant is off in **Configurações**, none of that is sent. Each call's usage (provider, model, time, cost) is recorded in Beth Studio's AI usage tracking.
- History and saved queries stay only on this computer. History keeps the SQL text, so avoid putting secrets in statements. **Limpar tudo** deletes the history.

See also [Security and privacy](Security-and-privacy).
