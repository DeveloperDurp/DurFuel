# Configuration

The process reads environment variables only. Production deployments must provide all required
values through a secret manager or protected environment file. `SESSION_SECRET` and `CSRF_SECRET`
must each be at least 32 bytes; errors identify only the variable name.

Required variables:

- `DATABASE_URL`: PostgreSQL URL.
- `APP_BASE_URL`: public HTTP or HTTPS origin.
- `SESSION_SECRET`, `CSRF_SECRET`: generated application secrets.
- `SMTP_URL`: SMTP or SMTPS URL; Compose points this at Mailpit.

Operational variables include `HOST`, `PORT`, `ENVIRONMENT`, `LOG_LEVEL`, HTTP timeout variables,
`OTEL_SERVICE_NAME`, and `OTEL_EXPORTER_OTLP_ENDPOINT`. OTel HTTP middleware uses the global OTel
provider and W3C propagation; exporters/providers are supplied by the deployment environment.

The release migration command requires only `DATABASE_URL`:

```sh
fueltracker migrate
```

The service command is explicit and never applies migrations:

```sh
fueltracker serve
```
