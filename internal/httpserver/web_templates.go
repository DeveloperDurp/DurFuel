package httpserver

const webTemplates = `
{{define "shell" -}}
<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="csrf-token" content="{{.CSRF}}">
<title>
{{.Title}} · Fueltracker</title>
<link rel="stylesheet" href="/styles.css">
</head>
<body>
<header class="app-header">
<a class="wordmark" href="/">Fueltracker</a>
{{if .ShowNav}}<nav aria-label="Primary">
<a href="/dashboard">Dashboard</a>
<a href="/vehicles">Vehicles</a>
<a href="/sessions">Sessions</a>
<a href="/tokens">Tokens</a>
<a href="/docs/api">API docs</a>
<form method="post" action="/logout">
<input type="hidden" name="csrf_token" value="{{.CSRF}}">
<button class="btn btn--ghost" type="submit">Sign out</button>
</form>
</nav>
{{end}}</header>
{{if .Message}}<div id="flash" class="alert alert--success" role="status">
{{.Message}}</div>
{{end}}
{{if .Error}}<div id="flash" class="alert alert--error" role="alert">
{{.Error}}</div>
{{end}}
<main class="page">
{{template "content" .}}</main>
<script src="/app.js" defer>
</script>
</body>
</html>
{{- end}}
{{define "landing"}}
{{define "content"}}<section class="hero stack">
<p class="eyebrow">A private fuel ledger</p>
<h1>Know what every fill-up tells you.</h1>
<p class="lead">Track the vehicles you own, keep the source numbers exact, and see useful summaries
when your history is ready.</p>
<div class="cluster">
<a class="btn btn--primary" href="/signup">Create an account</a>
<a class="link link--standalone" href="/login">Sign in</a>
</div>
</section>
{{end}}
{{template "shell" .}}
{{end}}
{{define "signup"}}
{{define "content"}}<section class="auth-card panel stack">
<p class="eyebrow">Start a private ledger</p>
<h1>Create your account</h1>
<p>We will send a verification link before you can sign in.</p>
<form method="post" action="/signup" class="stack" hx-post="/signup" hx-target="body" hx-swap="outerHTML">
<input type="hidden" name="csrf_token" value="{{.CSRF}}">
<label for="email">Email address</label>
<input class="field" id="email" name="email" type="email" autocomplete="email" value="{{index .Form "email"}}" required>
<label for="password">Password</label>
<input class="field" id="password" name="password" type="password" autocomplete="new-password" minlength="10" required>
<button class="btn btn--primary" type="submit">Create account</button>
</form>
<p>
<a class="link" href="/login">Already have an account?</a>
</p>
</section>
{{end}}
{{template "shell" .}}
{{end}}
{{define "login"}}
{{define "content"}}<section class="auth-card panel stack">
<p class="eyebrow">Private access</p>
<h1>Sign in</h1>
<form method="post" action="/login" class="stack" hx-post="/login" hx-target="body" hx-swap="outerHTML">
<input type="hidden" name="csrf_token" value="{{.CSRF}}">
<label for="email">Email address</label>
<input class="field" id="email" name="email" type="email" autocomplete="email" value="{{index .Form "email"}}" required>
<label for="password">Password</label>
<input class="field" id="password" name="password" type="password" autocomplete="current-password" required>
<button class="btn btn--primary" type="submit">Sign in</button>
</form>
<p>
<a class="link" href="/forgot">Forgot your password?</a>
</p>
<p>
<a class="link" href="/signup">Create an account</a>
</p>
</section>
{{end}}
{{template "shell" .}}
{{end}}
{{define "forgot"}}
{{define "content"}}<section class="auth-card panel stack">
<p class="eyebrow">Account recovery</p>
<h1>Reset your password</h1>
<p>Enter your email and, if an account matches, we will send a reset link.</p>
<form method="post" action="/forgot" class="stack" hx-post="/forgot" hx-target="body" hx-swap="outerHTML">
<input type="hidden" name="csrf_token" value="{{.CSRF}}">
<label for="email">Email address</label>
<input class="field" id="email" name="email" type="email" autocomplete="email" required>
<button class="btn btn--primary" type="submit">Send reset link</button>
</form>
</section>
{{end}}
{{template "shell" .}}
{{end}}
{{define "reset"}}
{{define "content"}}<section class="auth-card panel stack">
<p class="eyebrow">Account recovery</p>
<h1>Choose a new password</h1>
<form method="post" action="/reset" class="stack" hx-post="/reset" hx-target="body" hx-swap="outerHTML">
<input type="hidden" name="csrf_token" value="{{.CSRF}}">
<input type="hidden" name="token" value="{{index .Form "token"}}">
<label for="password">New password</label>
<input class="field" id="password" name="password" type="password" autocomplete="new-password" minlength="10" required>
<button class="btn btn--primary" type="submit">Update password</button>
</form>
</section>
{{end}}
{{template "shell" .}}
{{end}}
{{define "message"}}
{{define "content"}}<section class="auth-card panel stack">
<h1>
{{.Title}}</h1>
<p>
{{.Message}}</p>
<a class="btn btn--primary" href="/login">Continue to sign in</a>
</section>
{{end}}
{{template "shell" .}}
{{end}}
{{define "error"}}
{{define "content"}}<section class="auth-card panel stack">
<h1>
{{.Title}}</h1>
<p>
{{.Error}}</p>
<a class="link" href="/login">Return to sign in</a>
</section>
{{end}}
{{template "shell" .}}
{{end}}
{{define "flash"}}<div id="flash" class="alert alert--success" role="status" hx-swap-oob="true">
{{.Message}}</div>
{{end}}
{{define "dashboard"}}
{{define "content"}}<section class="page-heading cluster">
<div>
<p class="eyebrow">Your ledger</p>
<h1>Dashboard</h1>
<p class="lead">Active vehicles and the next useful step.</p>
</div>
<a class="btn btn--primary" href="/vehicles/new">Add vehicle</a>
</section>
{{if .Vehicles}}<section class="grid" aria-label="Active vehicles">
{{range .Vehicles}}<article class="panel vehicle-card">
<div class="cluster cluster--between">
<div>
<h2>
{{.Nickname}}</h2>
<p class="muted">
{{.Mode}} tracking · {{.DistanceUnit}} / {{.VolumeUnit}}</p>
</div>
<span class="badge badge--positive">Active</span>
</div>
<p class="stat-value">—</p>
<p class="muted">Fuel summaries appear after your first entry.</p>
<a class="link" href="/vehicles/{{.ID}}/edit">Manage vehicle</a>
</article>
{{end}}</section>
{{else}}<section class="panel empty-state stack">
<span class="empty-mark" aria-hidden="true">+</span>
<h2>Add your first vehicle</h2>
<p>Your dashboard is ready. Start with a nickname and the units you use at the pump.</p>
<a class="btn btn--primary" href="/vehicles/new">Add vehicle</a>
</section>
{{end}}
{{end}}
{{template "shell" .}}
{{end}}
{{define "vehicles"}}
{{define "content"}}<section class="page-heading cluster">
<div>
<p class="eyebrow">Private profiles</p>
<h1>Vehicles</h1>
<p class="lead">Active and retired vehicles stay in your account.</p>
</div>
<a class="btn btn--primary" href="/vehicles/new">Add vehicle</a>
</section>
{{if .Vehicles}}<section class="grid" aria-label="Your vehicles">
{{range .Vehicles}}<article class="panel vehicle-card">
<div class="cluster cluster--between">
<h2>
{{.Nickname}}</h2>
{{if .Retired}}<span class="badge">Retired</span>
{{else}}<span class="badge badge--positive">Active</span>
{{end}}</div>
<dl class="detail-list">
<div>
<dt>Tracking</dt>
<dd>
{{.Mode}}</dd>
</div>
<div>
<dt>Units</dt>
<dd>
{{.DistanceUnit}} / {{.VolumeUnit}}</dd>
</div>
</dl>
<div class="cluster">
<a class="btn btn--secondary" href="/vehicles/{{.ID}}/edit">Edit</a>
{{if .Retired}}<form method="post" action="/vehicles/{{.ID}}/reactivate">
<input type="hidden" name="csrf_token" value="{{.CSRF}}">
<input type="hidden" name="version" value="{{.Version}}">
<button class="btn btn--ghost" type="submit">Reactivate</button>
</form>
{{else}}<form method="post" action="/vehicles/{{.ID}}/retire">
<input type="hidden" name="csrf_token" value="{{.CSRF}}">
<input type="hidden" name="version" value="{{.Version}}">
<button class="btn btn--ghost" type="submit">Retire</button>
</form>
{{end}}</div>
</article>
{{end}}</section>
{{else}}<section class="panel empty-state stack">
<h2>No vehicles yet</h2>
<p>Add one to make the dashboard useful.</p>
<a class="btn btn--primary" href="/vehicles/new">Add vehicle</a>
</section>
{{end}}
{{end}}
{{template "shell" .}}
{{end}}
{{define "vehicle-form"}}
{{define "content"}}<section class="form-card panel stack">
<p class="eyebrow">Vehicle profile</p>
<h1>
{{.Title}}</h1>
{{if .ConfirmMode}}<div class="dialog panel" role="dialog"
aria-labelledby="mode-change-title" aria-describedby="mode-change-copy">
<h2 id="mode-change-title">Start a new tracking period?</h2>
<p id="mode-change-copy">Changing from {{.Vehicle.Mode}} changes how future distance is interpreted.
Existing history stays in its current epoch.</p>
<p class="muted">Confirming creates a new calculation epoch.</p>
</div>
{{end}}<form method="post" action="{{if .Vehicle.Nickname}}/vehicles/{{.Vehicle.ID}}
{{else}}/vehicles{{end}}" class="stack" hx-post="{{if .Vehicle.Nickname}}/vehicles/{{.Vehicle.ID}}
{{else}}/vehicles{{end}}" hx-target="body" hx-swap="outerHTML">
<input type="hidden" name="csrf_token" value="{{.CSRF}}">
<input type="hidden" name="version" value="{{.Vehicle.Version}}">
{{if .ConfirmMode}}<input type="hidden" name="confirm_mode" value="yes">
{{end}}<label for="nickname">Nickname</label>
<input class="field" id="nickname" name="nickname" autocomplete="nickname" value="{{.Vehicle.Nickname}}" required>
<div class="form-grid">
<div>
<label for="make">Make <span class="muted">(optional)</span>
</label>
<input class="field" id="make" name="make" autocomplete="organization" value="{{if .Vehicle.Make}}
{{.Vehicle.Make}}
{{end}}">
</div>
<div>
<label for="model">Model <span class="muted">(optional)</span>
</label>
<input class="field" id="model" name="model" value="{{if .Vehicle.Model}}
{{.Vehicle.Model}}
{{end}}">
</div>
<div>
<label for="year">Year <span class="muted">(optional)</span>
</label>
<input class="field" id="year" name="year" type="number" inputmode="numeric" min="1886" max="2100"
autocomplete="off" value="{{if .Vehicle.Year}}
{{.Vehicle.Year}}
{{end}}">
</div>
</div>
<div class="form-grid">
<div>
<label for="currency">Currency</label>
<select class="field" id="currency" name="currency">
<option value="USD"{{if eq .Vehicle.Currency "USD"}} selected{{end}}>USD</option>
<option value="EUR"{{if eq .Vehicle.Currency "EUR"}} selected{{end}}>EUR</option>
<option value="GBP"{{if eq .Vehicle.Currency "GBP"}} selected{{end}}>GBP</option>
</select>
</div>
<div>
<label for="mode">Tracking mode</label>
<select class="field" id="mode" name="mode">
<option value="odometer"{{if eq .Vehicle.Mode "odometer"}} selected{{end}}>Odometer</option>
<option value="trip"{{if eq .Vehicle.Mode "trip"}} selected{{end}}>Trip distance</option>
</select>
</div>
</div>
<div class="form-grid">
<div>
<label for="distance_unit">Distance</label>
<select class="field" id="distance_unit" name="distance_unit">
<option value="mi"{{if eq .Vehicle.DistanceUnit "mi"}} selected{{end}}>Miles</option>
<option value="km"{{if eq .Vehicle.DistanceUnit "km"}} selected{{end}}>Kilometres</option>
</select>
</div>
<div>
<label for="volume_unit">Volume</label>
<select class="field" id="volume_unit" name="volume_unit">
<option value="gal_us"{{if eq .Vehicle.VolumeUnit "gal_us"}} selected{{end}}>US gallons</option>
<option value="gal_imp"{{if eq .Vehicle.VolumeUnit "gal_imp"}} selected{{end}}>Imperial gallons</option>
<option value="l"{{if eq .Vehicle.VolumeUnit "l"}} selected{{end}}>Litres</option>
</select>
</div>
</div>
<input type="hidden" name="economy_unit" value="distance_per_volume">
<input type="hidden" name="timezone" value="UTC">
<div class="cluster">
<button class="btn btn--primary" type="submit">
{{if .ConfirmMode}}Confirm mode change{{else}}Save vehicle{{end}}</button>
<a class="btn btn--secondary" href="/vehicles">Cancel</a>
</div>
</form>
</section>
{{end}}
{{template "shell" .}}
{{end}}
{{define "sessions"}}
{{define "content"}}<section class="page-heading">
<p class="eyebrow">Account security</p>
<h1>Sessions</h1>
<p class="lead">Only your active browser sessions are shown.</p>
</section>
<section class="panel table-wrap">
<table>
<caption class="sr-only">Your sessions</caption>
<thead>
<tr>
<th>Created</th>
<th>Expires</th>
<th>Status</th>
<th>Action</th>
</tr>
</thead>
<tbody>
{{range .Sessions}}<tr>
<td>
{{.CreatedAt.Format "2006-01-02"}}</td>
<td>
{{.ExpiresAt.Format "2006-01-02"}}</td>
<td>
{{if .RevokedAt}}Revoked{{else}}Active{{end}}</td>
<td>
{{if not .RevokedAt}}<form method="post" action="/sessions/{{.ID}}/revoke">
<input type="hidden" name="csrf_token" value="{{$.CSRF}}">
<button class="btn btn--destructive" type="submit">Revoke</button>
</form>
{{end}}</td>
</tr>
{{else}}<tr>
<td colspan="4">No session history yet.</td>
</tr>
{{end}}</tbody>
</table>
</section>
{{end}}
{{template "shell" .}}
{{end}}
{{define "tokens"}}
{{define "content"}}<section class="page-heading">
<p class="eyebrow">Developer access</p>
<h1>Personal access tokens</h1>
<p class="lead">Create narrowly scoped tokens. The secret is shown once and never stored.</p>
</section>
{{if .Secret}}<section class="panel stack" aria-labelledby="secret-title">
<h2 id="secret-title">Copy this secret now</h2>
<p class="alert alert--warning">This is the only reveal. Refreshing or leaving this page loses it.</p>
<label for="pat-secret">Personal access token</label>
<input id="pat-secret" class="field num" readonly value="{{.Secret}}" autocomplete="off">
<button class="btn btn--secondary" type="button" data-copy-from="pat-secret">Copy token</button>
</section>
{{end}}<section class="panel stack">
<h2>Create a token</h2>
<form method="post" action="/tokens" class="stack">
<input type="hidden" name="csrf_token" value="{{.CSRF}}">
<label for="token-name">Name</label>
<input id="token-name" class="field" name="name" maxlength="80" required autocomplete="off">
<fieldset>
<legend>Scopes</legend>
{{range $scope := (scopes)}}<label class="checkbox">
<input type="checkbox" name="scope" value="{{$scope}}">
{{$scope}}</label>
{{end}}</fieldset>
<label for="token-expires">Expires on <span class="muted">(optional)</span>
</label>
<input id="token-expires" class="field" type="date" name="expires">
<button class="btn btn--primary" type="submit">Create token</button>
</form>
</section>
<section class="panel table-wrap">
<h2>Your tokens</h2>
<table>
<caption class="sr-only">Your personal access tokens</caption>
<thead>
<tr>
<th>Name</th>
<th>Scopes</th>
<th>Expires</th>
<th>Last used</th>
<th>Action</th>
</tr>
</thead>
<tbody>
{{range .Tokens}}<tr>
<td>
{{.Name}}</td>
<td class="num">
{{range .Scopes}}
{{.}} {{end}}</td>
<td>
{{if .ExpiresAt}}
{{.ExpiresAt.Format "2006-01-02"}}
{{else}}Never{{end}}</td>
<td>
{{if .LastUsedAt}}
{{.LastUsedAt.Format "2006-01-02 15:04 UTC"}}
{{else}}Never{{end}}</td>
<td>
<form method="post" action="/tokens/{{.ID}}/revoke">
<input type="hidden" name="csrf_token" value="{{$.CSRF}}">
<button class="btn btn--destructive" type="submit">Revoke</button>
</form>
</td>
</tr>
{{else}}<tr>
<td colspan="5">No tokens yet.</td>
</tr>
{{end}}</tbody>
</table>
</section>
{{end}}
{{template "shell" .}}
{{end}}
{{define "api-docs"}}
{{define "content"}}<section class="page-heading">
<p class="eyebrow">Developer guide</p>
<h1>Fueltracker API</h1>
<p class="lead">The self-hosted contract and examples for your tracker.</p>
<p>
<a class="btn btn--primary" href="/docs/api/openapi.yaml" download>Download OpenAPI</a>
</p>
<p class="muted">Served OpenAPI SHA-256: <code>
{{.Digest}}</code>
</p>
</section>
<section class="panel stack">
<h2>Authentication and scopes</h2>
<p>Send a PAT in <code>Authorization: Bearer</code>. Tokens are scoped to the smallest operation set.
Never place a token in a URL, shell history, browser storage, or logs.</p>
<ul>
<li>
<code>vehicles:read</code> reads vehicles.</li>
<li>
<code>vehicles:write</code> creates and changes vehicles.</li>
<li>
<code>fuel_entries:read</code> reads entries.</li>
<li>
<code>fuel_entries:write</code> submits and changes entries.</li>
<li>
<code>stats:read</code> reads statistics.</li>
<li>
<code>exports:read</code> downloads exports.</li>
</ul>
</section>
<section class="panel stack">
<h2>Write safety</h2>
<p>Creates require a unique <code>Idempotency-Key</code>. Replaying the same key and body returns the original response;
changing the body returns <code>422</code>. Updates and deletes require a strong <code>ETag</code>
in <code>If-Match</code>;
stale writes return <code>412</code>.</p>
<p>Responses include RFC 9331 rate headers. Errors use RFC 9457 <code>application/problem+json</code>.</p>
</section>
<section class="panel stack">
<h2>Copy-paste examples</h2>
<pre>
<code>export FUELTRACKER_BASE_URL="https://your-fueltracker.example"
{{end}}
{{template "shell" .}}
{{end}}
`
