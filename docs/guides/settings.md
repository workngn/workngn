---

title: Https and settings
summary: Put https in front of the server, and set its address, sign-up, mail, AI services and files.
group: server
order: 2
---

**Tried on 2026-12-25,** on Linux (Debian 13 and Ubuntu 24.04, on ARM) and on a Mac with Docker Desktop. The Linux servers ran inside Docker. On 2026-12-26, all of it also worked on Ubuntu 24.04 on x86-64, at GitHub. **Not tried yet:** a real address with a public certificate.

## Offer https

By default, Docker makes the server available only on this computer, without encryption. Put a program in front of it that offers `https`. With [Caddy](https://caddyserver.com/docs/install), this is the whole `Caddyfile`. On Linux, it's `/etc/caddy/Caddyfile`. Replace everything in it, for example with `sudo nano /etc/caddy/Caddyfile`:

```
chat.example.com {
	reverse_proxy 127.0.0.1:8080
}
```

Then run `sudo systemctl reload caddy`. Caddy gets the certificate by itself, if your address leads to this computer and the ports 80 and 443 are open to the internet. If the page doesn't open after a minute, `sudo journalctl -u caddy --since -10min` says why.

Caddy does the rest by itself. Set up another program, also called a proxy, so that it:

- passes on live connections (WebSocket), and leaves a quiet one open for at least 60 seconds. The server gives a sign of life every 25 seconds
- passes on the host exactly as the browser sent it (`Host`), without adding or removing a port. Otherwise the page opens, but new messages come late
- allows uploads of at least 25 MB, the most that one file can have
- sets `X-Forwarded-Proto`, and adds the visitor's address at the end of `X-Forwarded-For`

For nginx, this does all of it. Replace the name, the two paths of your certificate, and the port if you changed it:

```
server {
	listen 443 ssl;
	server_name chat.example.com;
	ssl_certificate /path/to/certificate.pem;
	ssl_certificate_key /path/to/key.pem;

	client_max_body_size 25m;

	location / {
		proxy_pass http://127.0.0.1:8080;
		proxy_http_version 1.1;
		proxy_set_header Upgrade $http_upgrade;
		proxy_set_header Connection "upgrade";
		proxy_set_header Host $http_host;
		proxy_set_header X-Forwarded-Proto $scheme;
		proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
		proxy_read_timeout 60s;
	}
}
```

`sudo nginx -t` checks the file, and `sudo systemctl reload nginx` starts using it.

Then tell the server to believe that program. Otherwise everyone behind it shares one limit: after 20 failed sign-ins, all of them have to wait. In Docker, the program appears under an address of Docker's own. This command shows the gateway IP.

```bash
docker network inspect workngn_outside --format '{{(index .IPAM.Config 0).Gateway}}'
```

If that IP is the proxy's address, put it in `.env`, such as `TRUSTED_PROXIES=172.18.0.1`, and run `docker compose up -d --wait`. Look again after `docker compose down`, because the address can change. Trust only the proxy's address. Keep `127.0.0.1` in `ADDRESS`, also with another port. Anyone connecting from a trusted address can invent visitor addresses and get around these limits.

## Change the address later

A server that people tried without a name, `https` or email can get all three later. Messages, tickets and files stay. Plan an evening for it, because everyone signs in again and connects their computers again.

1. **Tell everyone the day before.** They finish agent work, send what they've begun to write, and check that the email address in their account is right. Whoever connected a computer notes the folders and rules under "Folders for agents", then opens "Computers" and disconnects it, **while the old address still works**.
2. **Set the address.** Set up `https` as above. In `.env`, set `ADDRESS=127.0.0.1:8080`, `PUBLIC_URL=https://chat.example.com` and `PREVIOUS_PUBLIC_URL=http://192.168.1.20:8080`, with your own addresses and nothing behind them. Set `TRUSTED_PROXIES` as above.
3. **Set the email.** Set `MAIL_SERVER` and `MAIL_FROM`, and `MAIL_USER` with `MAIL_PASSWORD` if your mail service needs them. Run `docker compose up -d --wait`, then `docker compose logs server`. The log names the address that counts.
4. **Try it.** Open the new address, choose "Forgot your password?" and enter your own email address. If the email arrives, you're done with it. Don't use the link: a new password signs you out everywhere and disconnects your computers. From now on, these links go by email. Nobody has to confirm the address of an account that they already have.
5. **Share the new address.** People sign in there. In the app, they choose "Switch Server…". They connect their computers again, choose them for their agents and allow the folders.

What people notice:

- **Links in messages and tickets** that were written with the old address open in the page, as long as `PREVIOUS_PUBLIC_URL` is set. Everyone who opens the page can see that address.
- **Invite links** still work until they expire, if you replace everything before `/join#` with the new address. For a new password or a new email address, ask for a new link.
- **The old address**, if it still leads to the server, only names the new one. Drafts and choices that a browser saved for it stay there.
- **Connected tools** with a sign-in may ask people to sign in again. If you registered Workngn at such a service yourself, change its callback address there.

If something doesn't work:

- **Somebody can't sign in and gets no email.** Make a [reset link](/docs/commands/) for them.
- **A computer was still connected.** Disconnect it under "Computers" at the new address. Then run `workngn-runner disconnect` and `workngn-runner connect https://chat.example.com` on it. If it was connected in the Mac app, run `/Applications/Workngn.app/Contents/MacOS/workngn-runner disconnect` in Terminal instead, and connect it in the app.
- **Nobody gets in.** Put the old lines back into `.env`, remove `PREVIOUS_PUBLIC_URL`, and run `docker compose up -d --wait`. The old address works again, and people are still signed in there.

## Settings

They go into the file `.env`, one on each line. Run `docker compose up -d --wait` after a change. Expect a healthy server. For invalid values, check `docker compose logs server` and Compose's own error. Check names yourself. Compose ignores misspelled settings.

Invalid settings stop startup. Empty values use the defaults, except for `FILES_LIMIT_GB`. `ADDRESS` sets the host IP and port that Compose forwards to port 8080 in the container. It defaults to `127.0.0.1:8080`. Another IP can expose unencrypted traffic. An invalid mapping or a port already in use prevents startup.

| Setting                      | What it is                                                                                                                                                                                                                                                               |
| ---------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `PREVIOUS_PUBLIC_URL` | Optional. The old address, including scheme and port, without a path. The page receives this address so old message links still work. Only the new HTTPS address in `PUBLIC_URL` serves the workspace |
| `PUBLIC_URL`                 | Where people open the page. Use `http://` or `https://` and a host, optionally followed by a port from 1 to 65535. The server removes one trailing slash. Leave out credentials, paths, queries and fragments. There is no default. Email and `reset-link` require it. For tools with browser sign-in use `https` except on `localhost` or a loopback IP    |
| `OPEN_SIGN_UP`               | Only `true` and `false` work. With `true`, anyone can create an account. With the default `false`, the first person needs the link or the setup code from the server's log, and later people need an invite link                                                         |
| `MAIL_SERVER`                | A host name or IP address and a port, such as `smtp.example.com:587`. The port must be 1 to 65535                                                                                                                                                                        |
| `MAIL_FROM`                  | One valid sender address, such as `Workngn <workngn@example.com>`                                                                                                                                                                                                        |
| `MAIL_USER`, `MAIL_PASSWORD` | Set both to sign in to the mail server, or leave both empty                                                                                                                                                                                                              |
| `AI_LOCAL_SERVICES`          | By default, only public addresses over HTTPS work. List exceptions as numeric IP addresses with ports from 1 to 65535, such as `192.168.1.20:11434` or `[fd00::20]:11434`. For a service on this same computer, use its address in your network, because `127.0.0.1` is the container itself. Names, `0.0.0.0` and `::` are refused                                                              |
| `TOOLS_LOCAL_ADDRESSES`      | The same for tools that owners connect, such as `192.168.1.30:8443`                                                                                                                                                                                                      |
| `TRUSTED_PROXIES`            | By default, the server ignores `X-Forwarded-For`. List trusted proxy IP addresses or networks, such as `172.18.0.1` or `172.18.0.0/16`. Use the network's first address. No names, ports, `/0` or IPv4-mapped IPv6 networks                                              |
| `FILES_LIMIT_GB`             | Total space for uploads across all workspaces. Use a whole number from 1 to 1,000,000. Leave the setting out for the default of 10 GiB, because an empty value stops the server. Each GiB is 1,073,741,824 bytes. The server refuses uploads that would exceed the limit |
| `SOURCE_URL`                 | If you changed the program and others use it, give the `https` or `http` address of your source, without sign-in details. The page links to it, as the license asks                                                                                                                           |

Separate entries in `AI_LOCAL_SERVICES`, `TOOLS_LOCAL_ADDRESSES` and `TRUSTED_PROXIES` with commas. Spaces around entries are fine. Empty entries and IPv6 zone names are refused. The server treats individual IPv4-mapped IPv6 addresses as IPv4.

Any workspace owner can use the exact addresses and ports in `AI_LOCAL_SERVICES` and `TOOLS_LOCAL_ADDRESSES`, even over unencrypted HTTP. List only AI services in the first, and only tools in the second.

**Put a password in single quotes,** such as `MAIL_PASSWORD='pa$word'`. Otherwise `$` has a meaning of its own.

## Mail

Leave all four `MAIL_` settings empty to turn email off. If you set any of them, you need `MAIL_SERVER`, `MAIL_FROM` and `PUBLIC_URL`. The server checks the connection and sign-in when it sends mail.

Port `465` uses TLS from the start. Other ports require STARTTLS, except for `localhost`, `127.0.0.1` and `::1`, where mail and credentials travel without encryption. With TLS, the server checks the certificate. If an email can't be sent, the reason is in the server's log, after a few minutes at the latest. The page doesn't say so. `localhost` as `MAIL_SERVER` doesn't lead to this computer if the server runs in a container. Some companies that rent out servers block the ports 25 and 465. Use port 587 there.

To try it, choose "Forgot your password?" on the sign-in page and request a link for your account. Check your inbox and, if nothing arrives, the server log.

Without a mail server, people get no password reset links by email and no notice at their old address when they change it. Use the [password reset command](/docs/commands/).
