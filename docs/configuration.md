# Configuration

The process reads environment variables only. Production deployments must provide all required
values through a secret manager or protected environment file.

Required variables:

- `DATABASE_URL`: PostgreSQL URL.
- `APP_BASE_URL`: public HTTP or HTTPS origin.
- `SMTP_URL` must use `smtp://`. Compose points this at Mailpit. The adapter negotiates STARTTLS
  when advertised. Implicit TLS (`smtps://`) is rejected at startup to prevent a plaintext downgrade.

Set `SMTP_FROM` to a bare sender address accepted by the relay. It defaults to
`noreply@localhost` for development and is independent of the SMTP login.
Operational variables include `HOST`, `PORT`, `LOG_LEVEL`, and HTTP timeouts.

The release migration command requires only `DATABASE_URL`:

```sh
fueltracker migrate
```

The service command is explicit and never applies migrations:

```sh
fueltracker serve
```
