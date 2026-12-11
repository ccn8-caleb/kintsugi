# Where configuration should live

Every service needs settings: ports, URLs, feature switches, credentials. Where each one is kept decides who can see it, who can change it, how a change is reviewed, and whether two services can quietly disagree about it. This page explains the four places Kintsugi recommends, and how to choose between them.

Kintsugi's **Configs & Secrets** page (`/secrets`) applies these rules: it groups every config by where it should live and flags secrets that are in the wrong place.

## The short version

| Kind of value | Where it lives | Examples |
|---|---|---|
| **Secret**: grants access if someone else learns it | A **secret store** (OpenBao/Vault, AWS SSM `SecureString`), never Git | Passwords, API tokens, OAuth client secrets, connection strings |
| **Per-environment**: differs between deployments | **One set per environment**: an overlay in Git or parameters under `/<app>/<env>/` in a store | Public URLs, SSO issuer URLs, OAuth client IDs, bind addresses |
| **Shared**: several services must agree on it | **One definition** that every service reads | A queue name, a common log format, an internal service address |
| **Service setting**: belongs to one service, changes with its code | **Git**, next to the code that reads it | Ports, retention periods, feature switches, timeouts |

In all four cases the service itself reads plain **environment variables**. Where the value comes from is a deployment concern, not something the code knows about. This is the [Twelve-Factor App](https://12factor.net/config) rule, and it is what lets the same image run anywhere.

## How to decide

```mermaid
flowchart TD
    A[A new setting] --> B{Would it grant access<br/>if someone else saw it?}
    B -- yes --> S[Secret store]
    B -- no --> C{Does it differ between<br/>deployments?}
    C -- yes --> E[Per environment]
    C -- no --> D{Do several services<br/>need the same value?}
    D -- yes --> H[One shared definition]
    D -- no --> G[Git, next to the service]
```

Ask the questions in this order. A value that is both secret and per-environment, such as a production database password, is a secret first: it goes in the store, under that environment's path.

## The four places

### 1. Secrets: the secret store

A secret is anything that grants access: passwords, tokens, private keys, OAuth client secrets, and **connection strings**, which usually embed a password (`DATABASE_URL`, `REDIS_URL`).

**Why not Git:** Git keeps everything forever. A secret committed once stays in the history after it is "removed", in every clone and every fork. Repositories are read by more people and more tools (CI, editors, AI assistants) than should ever hold production credentials.

**Why a store:**
- It controls **who can read which secret**. Kintsugi's own token can list and describe secrets but cannot read a value.
- It keeps **versions and change times**, so you can tell when a secret was last rotated.
- It **audits access**.
- **Rotation** is a single write in one place, not a commit and a redeploy everywhere.

**In the repository**, write only the *name*: an empty line in `.env.example` (`ADMIN_PASSWORD=`), a `${VAR}` reference in Compose, or an `ExternalSecret` that points at the store path. Kintsugi flags a secret whose value is written into the repository as **Hard-coded**.

### 2. Per-environment values: one set per deployment

These are values that are right for one deployment and wrong for another: the portal's public URL, the SSO issuer, the OAuth client ID (each environment registers its own app), the address a service binds to.

**The risk** is a single file with one deployment's values in it. Every other deployment then overrides it by hand, and one day someone forgets.

**Two good patterns:**
- **Overlays in Git:** a base configuration plus one small overlay per environment. Examples are Kustomize `overlays/production`, `compose.yaml` plus `compose.prod.yaml`, or one `.env.<env>` per environment kept outside Git. Changes are reviewed, and the differences between environments are visible in a diff.
- **A parameter store:** values under `/kintsugi/production/PUBLIC_URL`, `/kintsugi/staging/PUBLIC_URL`, and so on, in SSM Parameter Store as plain `String` parameters, or in OpenBao. This suits values that operators change without a code release, or that other systems already publish there.

Keep the *default* in Git (`.env.example`) either way, so a new developer can see that the setting exists and roughly what it looks like.

### 3. Shared values: define them once

When two services need the same value, each one keeping its own copy guarantees that they will eventually disagree. Define the value once and have every service read it: a shared Compose `env_file`, a common ConfigMap, or one parameter in the store.

**Watch for the same value under different names.** Kintsugi only recognizes shared values that use the *same* name, so a pair under two names has to be noticed by a person. Rename one to match the other, or derive one from the other. This repository had such a pair: the portal's `GRAFANA_URL` and the monitoring stack's `GRAFANA_ROOT_URL` both held Grafana's address. After the portal's variable was renamed to `GRAFANA_ROOT_URL`, it shows under *Shared across projects*.

### 4. Service settings: Git, next to the code

Most configuration belongs to a single service and changes when its code changes: ports, retention periods, timeouts, feature switches, the list of SSO providers. Keep it in Git, in the same change as the code that reads it:
- **Reviewed:** a pull request shows the new setting alongside the code that needs it.
- **Versioned with the code:** rolling back a release rolls back its configuration too.
- **Discoverable:** `.env.example` documents every setting and its default.

**Wiring** belongs here too: values a Compose file or manifest *builds* from other variables, such as `GF_AUTH_GENERIC_OAUTH_TOKEN_URL: "${AUTHENTIK_URL}/application/o/token/"`. The wiring stays in the file that assembles the service; the variables it uses are placed by their own rules.

## Moving a setting to a central store: when it's worth it

Centralizing everything is a common overcorrection. Moving a plain setting out of Git costs you review, history and rollback, and adds a second source of truth and a startup dependency. Move a setting only when at least one of these is true:
- It is a **secret**.
- It **differs per environment** and overlays have become hard to manage.
- **Several services** must agree on it.
- Operators need to **change it without a release**. Kintsugi's own runtime settings, such as environments, branding and costs, are kept in its database for this reason.

## How Kintsugi checks this

The `/secrets` page scans the repository (`.env` examples, Compose files, Kubernetes manifests), the watched containers and the secret store, then:
- **Groups configs** into *Per environment*, *Shared across projects* and *Keep in Git*.
- **Flags secrets:** *Hard-coded* (a value in the repository), *Missing in store*, *Not in runtime* (declared but absent from the running container), *Rotation due* (older than `SECRETS_MAX_AGE_DAYS`), and *Not declared* (in the store, but nothing refers to it).

The grouping is a **suggestion** drawn from names and declarations. Names ending in `_URL`, `_HOST`, `_ADDR`, `_CLIENT_ID` and similar count as per-environment, and a name declared by more than one project counts as shared. A name says what a value *usually* is, not what it is in your setup, so treat a surprising group as a prompt to check, not a verdict.

## Further reading

- [The Twelve-Factor App: Config](https://12factor.net/config)
- [`secrets-inventory.md`](./design/secrets-inventory.md): how Kintsugi's Configs & Secrets inventory works
- [`platform-requirements.md`](./platform-requirements.md): the secret stores Kintsugi reads, and the permissions it needs
