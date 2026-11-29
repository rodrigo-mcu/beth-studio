# SSH, serial and SFTP

Beth Studio saves SSH hosts and serial ports, opens each one as an ordinary terminal, and has its own SFTP window for uploading and downloading files. All of this works on Windows, from the Studio's **SSH e Serial** (SSH and Serial) screen.

An SSH or serial session runs inside the [persistent host](Persistent-host-and-restore), like any other terminal. Closing the Studio tab does not drop the session.

> Suggested screenshot: "SSH e Serial" screen with the host list on the left and one host's details on the right.

## How to use

### Save and open an SSH host

1. In the Studio side panel, click the **SSH e Serial** button.
2. On the **SSH** tab, click **Novo host** (New host).
3. Fill in **Nome na lista** (Name in list), **Endereço (host ou IP)** (Address, host or IP), **Usuário** (User) and **Porta** (Port). If you like, also fill in **Grupo** (Group), **Etiqueta** (Label), **Cor** (Color), **Notas** (Notes) and **Pasta inicial dos arquivos (SFTP)** (Initial files folder).
4. Under **Autenticação** (Authentication), choose a method:
   - **Senha** (Password): tick **Salvar a senha (cifrada com a conta do Windows)** (Save the password, encrypted with the Windows account) so you do not have to type it again. Without it, the terminal asks for the password when connecting.
   - **Arquivo de chave** (Key file): enter the **Arquivo da chave privada** (Private key file, for example `~/.ssh/id_ed25519`). If the key has a passphrase, you can keep it with **Salvar a frase-senha (cifrada)** (Save the passphrase, encrypted).
   - **Agente SSH do Windows** (Windows SSH agent): uses the keys loaded in the "OpenSSH Authentication Agent" service (add them with `ssh-add`). Beth Studio stores no credential.
5. Click **Testar conexão** (Test connection) to check that the server answers, then **Salvar** (Save).
6. In the list, double-click the host, or select it and click **Conectar** (Connect). The terminal opens in a new tab.

To bring in hosts you already have, click **Importar** (Import; **Importar do ~/.ssh/config**, Import from ~/.ssh/config), tick the ones you want and confirm. You can also **Duplicar** (Duplicate), **Editar** (Edit) and **Apagar** (Delete) a host. The search box at the top of the list searches by name, address and group.

### Open a serial port

1. In **SSH e Serial**, open the **Serial** tab.
2. Click **Novo perfil serial** (New serial profile), or click one of the **Portas detectadas** (Detected ports) to create a profile from it. The refresh button looks for ports again.
3. Set **Porta** (Port, for example `COM3`), **Velocidade (baud)** (Speed), **Bits de dados** (Data bits), **Paridade** (Parity), **Bits de parada** (Stop bits) and **Controle de fluxo** (Flow control: **Nenhum** (None), **Hardware (RTS/CTS)** or **Software (XON/XOFF)**). The defaults are 115200 8N1, no flow control.
4. Choose what Enter sends (**Enter envia** (Enter sends): CR, LF or CR+LF). If you like, tick **Eco local (mostrar o que eu digito)** (Local echo, show what I type) and **Hora em cada linha recebida** (Timestamp on each received line).
5. Optionally, fill in **Salvar o que chegar em arquivo (opcional)** (Save what arrives to a file, optional) with a full path. Received text is appended to the end of that file.
6. Click **Salvar** and then **Conectar**.

To end the serial session from the keyboard, use `Ctrl+]` (as in telnet). Closing the terminal from the Studio also ends it.

### Upload and download files (SFTP)

1. In **SSH e Serial**, select an SSH host.
2. Click **Janela SFTP** (SFTP window). A separate Windows window opens, with its own taskbar button. You can open several at once.
3. The window shows two panes, **Local** and **Remoto** (Remote), and a queue of uploads and downloads with progress, speed and a cancel option.
4. If you prefer to stay inside the Studio, click **Arquivos (SFTP)** (Files). It is a simple file browser for the host: drag files onto the folder to upload, and use the icons to download (to the Downloads folder), rename, delete, create a folder and go up one level.

With an SSH terminal open, the SFTP button in the terminal header opens the same window. This only works if the terminal came from a saved host. From the command line: `bethstudio-web.exe --sftp <host-id>`.

### Agent login on a remote server

When you run an AI agent inside an SSH session, it often prints an `http://localhost:PORT/...` link for you to sign in. That link does not work on your PC, because the port exists only on the server. Beth Studio handles it on its own:

1. The session detects the printed link.
2. It opens the same port on this PC and forwards each connection through the SSH session that is already open.
3. It opens the link in the Windows default browser.
4. The terminal shows a gray line saying the port was forwarded.

You do not need to configure anything.

## The `bethstudio-tool.exe` executable

`bethstudio-tool.exe` is the program that runs inside the terminal of an SSH or serial session. The host creates the terminal by running `bethstudio-tool.exe --ssh <id>` or `bethstudio-tool.exe --serial <id>`, where `<id>` is the identifier of the saved host or profile.

What it does:

- Reads the saved host or profile and, for SSH, the credential kept in the Windows vault.
- Connects, asks for a remote terminal the size of yours, and follows resizes.
- Connects keyboard and screen to the remote session (or to the COM port) until the other side exits.
- Asks its questions in the terminal itself: confirming the key of a new server, and asking for a password without echo.
- On serial, if the port does not exist or goes away (USB cable unplugged), it waits for it to come back without closing the terminal.
- On error, it shows a message in Portuguese and waits for a key before closing.

It is built from the same code as `bethstudio-web.exe`, but as a console program. That is necessary because a program without a console cannot read keys inside a terminal. You do not normally run it by hand. The browser never sends a command line: only the type (`ssh` or `serial`) and the saved identifier, which the program checks before opening.

## Details and limits

**Where the data lives**

- SSH hosts: `%APPDATA%\bethstudio\ssh-hosts.json`. Metadata only (name, address, user, method, key path).
- Serial profiles: `%APPDATA%\bethstudio\serial-profiles.json`.
- Confirmed server keys: `%APPDATA%\bethstudio\ssh_known_hosts` (OpenSSH format).
- Password and passphrase: `%APPDATA%\bethstudio\secrets.dat`, encrypted with Windows data protection (DPAPI), tied to your user account. They never come back to the screen: the interface only knows whether a saved password exists. The same vault holds the AI provider keys (see [Agents and voice](Agents-and-voice)).

**What leaves the computer**

- The SSH session and SFTP talk only to the server you chose.
- SSH and files do not go through remote access: in [Phone and remote access](Phone-and-remote-access) they stay in the Studio window only.
- Serial ports are local.

**Trusting the server key**

- On the first connection, the terminal shows the key type and fingerprint and asks "Confiar nesta chave e continuar? (s/N)" (Trust this key and continue? (y/N)). Check it with whoever runs the server.
- If the key changes later, the connection is refused, with no option to continue on the spot. If the change is legitimate (server reinstalled), click **Esquecer chave salva…** (Forget saved key…) on the host and connect again.

**Limits and behavior**

- Windows only.
- When importing `~/.ssh/config`, `Host` blocks are read. `Include` and `Match` are not followed, and `ProxyJump` and `ProxyCommand` are not supported (they show as a warning on the candidate). Wildcard aliases do not become hosts.
- Port forwarding applies only to `http(s)` links with an explicit port of 1024 or higher. If the port is already in use on this PC, the terminal says so and suggests using the agent's device code, if it offers one.
- SFTP upload accepts up to 16 GB per file. Overwriting an existing file asks for confirmation. The file browser connection is closed after 3 minutes without use.
- The SFTP window does not go through the host: it uses only the saved data and opens its own connection.
- With the host in read-only mode, creating an SSH or serial terminal is disabled.
- If the host restarts empty, the Studio recreates the SSH and serial terminals from the saved host or port (see [Persistent host and restore](Persistent-host-and-restore)).
- The SSH terminal title is `user@host:port`.

## See also

- [Terminals and tabs](Terminals-and-tabs)
- [Detached terminal](Detached-terminal)
- [Security and privacy](Security-and-privacy)
- [CLI and API reference](CLI-and-API-reference)
