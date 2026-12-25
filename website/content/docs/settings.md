---

title: Https and settings
summary: Put https in front of the server, and set its address, sign-up, mail, AI services and files.
group: server
order: 2
---

**Tried on 2026-12-25,** on Linux (Debian 13 and Ubuntu 24.04, on ARM) and on a Mac with Docker Desktop. The Linux servers ran inside Docker. **Not tried yet:** a real address with a public certificate, and Linux on x86-64.

## Offer https

By default, Docker makes the server available only on this computer, without encryption. Put a program in front of it that offers `https`. With [Caddy](https://caddyserver.com/docs/install), this is the whole `Caddyfile`. On Linux, it's `/etc/caddy/Caddyfile`:

```
chat.example.com {
	reverse_proxy 127.0.0.1:8080
}
```

Then run `sudo systemctl reload caddy`. Caddy gets the certificate by itself, if your address leads to this computer and the ports 80 and 443 are open to the internet.

With another program, let it pass on live connections (WebSocket), set `X-Forwarded-Proto`, and add the visitor's address at the end of `X-Forwarded-For`.

Then tell the server to believe that program. Otherwise everyone behind the proxy shares one limit. After 20 failed sign-ins, everyone behind it has to wait. In Docker, the program appears under an address of Docker's own. This shows it:

```bash
docker network inspect workngn_outside --format '{{(index .IPAM.Config 0).Gateway}}'
```

Write it into `.env`, such as `TRUSTED_PROXIES=172.18.0.1`, and run `docker compose up -d`. Look again after `docker compose down`, because the address can change. Trust only the proxy's address. Keep `ADDRESS` at its default, `127.0.0.1:8080`. Anyone connecting from a trusted address can invent visitor addresses and get around these limits.

## Settings

They go into the file `.env`, one on each line. Run `docker compose up -d` after a change.

| Setting                      | What it is                                                                                                                                              |
| ---------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `PUBLIC_URL`                 | Where people open the page, such as `https://chat.example.com`. Reset links start with it                                                               |
| `OPEN_SIGN_UP`               | `true` lets anyone create an account. Otherwise, the first person needs the setup code that the server prints, and later people an invite link          |
| `MAIL_SERVER`                | The name and port of a mail server, such as `smtp.example.com:587`. Without it, the server sends no email                                               |
| `MAIL_FROM`                  | The address that emails come from                                                                                                                       |
| `MAIL_USER`, `MAIL_PASSWORD` | How to sign in to the mail server. Leave both out if it doesn't ask                                                                                     |
| `AI_LOCAL_SERVICES`          | IP addresses and ports of your AI services, such as `192.168.1.20:11434`, with commas between them. Without it, only public addresses over `https` work |
| `TOOLS_LOCAL_ADDRESSES`      | The same for tools that owners connect, such as `192.168.1.30:8443`                                                                                     |
| `FILES_LIMIT_GB`             | How much all uploaded files together may take, in whole gigabytes, from 1 to 1,000,000. Without it, 10                                                  |
| `TRUSTED_PROXIES`            | Programs in front of the server that say who the visitor is, such as `172.18.0.1`, with commas between them. Without it, the server believes nobody     |
| `ADDRESS`                    | Where the server listens on this computer. Without it, `127.0.0.1:8080`. Another address can open the server to the network without encryption          |

**Put a password in single quotes,** such as `MAIL_PASSWORD='pa$word'`. Otherwise `$` has a meaning of its own.

## Mail

Port 465 uses encryption from the start. On other ports, Workngn sends mail without encryption to `localhost`, `127.0.0.1` or `::1`. All other servers must offer STARTTLS on those ports. Workngn checks the certificate on encrypted connections. If an email can't be sent in the end, the reason is in the server's log after about two minutes. `localhost` as `MAIL_SERVER` doesn't lead to this computer if the server runs in a container.

To try it, ask for a link with "Forgot your password?" for your own account.

Without a mail server, everything works except the email for a forgotten password. You create that link [with a command](/docs/commands/).
