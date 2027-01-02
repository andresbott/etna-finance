# Etna
Personal finance App


## Screenshots
Account transaction list
![screen1.jpg](zarf/screen1.jpg)

Balance overview
![screen2.jpg](zarf/screen2.jpg)

## About 
Is an opinionated personal finance app to keep track of personal expenses and investment.

It builds on top of https://github.com/go-bumbu

**Important:** The project is in it's very early stages and not ready to be used


## Who can use Etna

Etna has no login of its own. `Auth.Method` in the config file selects one of two methods:

| Method | Who gets in |
| --- | --- |
| `none` (default) | Everyone who reaches the server. They can read and change all data. Without `Server.BindIp`, the main server listens on `127.0.0.1` only. |
| `proxy` | Everyone whom your reverse proxy admits. The proxy checks the user and sends the name in a request header. |

This applies to the main server (port 8085). A second server for metrics and health checks (port 9090) listens on all network interfaces by default, with both methods and without a login. To keep it on this machine, set `Observability.BindIp: "127.0.0.1"`.

An example for a proxy on the same machine:

```yaml
Server:
  BindIp: "127.0.0.1"
Auth:
  Method: proxy
  ProxyHeader:
    UserHeader: "Remote-User"
    TrustedProxies: ["127.0.0.1", "::1"]
```

Follow these five rules with `proxy`:

1. Etna must be reachable only through the proxy. With `proxy`, an empty `BindIp` listens on all network interfaces, so set `BindIp` or use a firewall.
2. The proxy must remove the user header from client requests. Otherwise a user can choose the name that Etna shows.
3. When a session has ended, the proxy should answer background requests with 401 and page requests with its login. It should choose by the `Accept` header of the request, not by the path.
4. A proxy on the same machine needs both `127.0.0.1` and `::1` in `TrustedProxies`.
5. Everyone whom the proxy admits shares all data. Etna has no separate data per user.

Etna ignores a key that it does not know, and upper and lower case matter. `method: proxy` instead of `Method: proxy` therefore counts as not set, which means `none`. Two things help you to notice this:

- Etna does not start if `TrustedProxies` is set and `Auth.Method` is not. With an explicit `Method: none`, it starts and logs a warning.
- With `Env.LogLevel` set to `info` (default) or `debug`, the log shows the method in use at every start, for example `auth method "proxy"`. The levels `warn` and `error` hide this line.

## Container image

Each release after v0.12.1 publishes `ghcr.io/andresbott/etna-finance` for amd64 and arm64. The tag is the version without the `v`, for example `1.2.3`. `1.2` and `latest` follow the newest full release.

The image uses the method `proxy` and does not start until you name the addresses of your reverse proxy:

```
docker run -d --name etna -p 127.0.0.1:8085:8085 \
  -e ETNA_AUTH_PROXYHEADER_TRUSTEDPROXIES_0=172.17.0.1 \
  -v etna-data:/var/lib/etna-finance \
  ghcr.io/andresbott/etna-finance:latest
```

`172.17.0.1` is the usual address of a proxy that runs on the Docker host. To try Etna on your own Linux machine without a proxy and without a login, use the host network:

```
docker run --rm --network host -e ETNA_AUTH_METHOD=none -e ETNA_SERVER_BINDIP=127.0.0.1 \
  -v etna-data:/var/lib/etna-finance ghcr.io/andresbott/etna-finance:latest
```

- **Data:** the volume `/var/lib/etna-finance` holds the database, the attachments, the backups and the task logs.
- **Settings:** override single values with `ETNA_*` variables, for example `ETNA_SETTINGS_MAINCURRENCY=EUR`, or mount your own file over `/etc/etna-finance/config.yaml`. The defaults are in [zarf/docker/config.yaml](zarf/docker/config.yaml), and [zarf/pkg/deb-config.yaml](zarf/pkg/deb-config.yaml) describes every key. You change the date format and the optional features in Etna, under Settings > Configuration.
- **Metrics:** port 9090 listens only inside the container. Set `ETNA_OBSERVABILITY_BINDIP=0.0.0.0` to let Prometheus reach it. It has no login.

For Kubernetes:

1. Run one replica with the strategy `Recreate`. Two pods must not use the same SQLite database.
2. Put a persistent volume on `/var/lib/etna-finance`, on block or local storage and not on NFS. Set `fsGroup: 1000`, because the image runs with the user and group ID 1000.
3. Set `ETNA_AUTH_PROXYHEADER_TRUSTEDPROXIES_0` to the addresses that your proxy connects from, usually the network range of the pods. Every pod in that range can then choose its user name, so allow only the proxy to reach port 8085 with a NetworkPolicy.
4. Use `GET /` on port 8085 for the probes. It needs no user.
5. Set `enableServiceLinks: false`. Kubernetes otherwise adds variables for each Service, and with a Service named `etna-server`, Etna does not start: it reads `ETNA_SERVER_PORT` as its own setting.
6. `runAsNonRoot: true`, `readOnlyRootFilesystem: true` and dropping all capabilities work. With a read-only root file system, mount an `emptyDir` on `/tmp`.

## Upgrading

### From v0.12.2 or older

1. **You now change the date format and the optional features in Etna, under Settings > Configuration.** The features are the investment instruments, RSU, paper trading and the simulators. A change needs no restart.
2. **The first start copies your values from the config file.** After that, Etna ignores the keys `DateFormat`, `InvestmentInstruments`, `Rsu`, `FinancialSimulator`, `TaxSimulator`, `PaperTrading`, `PensionSimulator` and `MortgageSimulator` of the section `Settings`, and their `ETNA_SETTINGS_*` variables. Delete them after the first start: Etna logs a warning while they are set.
3. **Backups now contain these settings.** The restore of an older backup keeps the current settings.

### From v0.11.4 or older

1. **Make a backup in Etna before you upgrade.** You need it only to go back. For the upgrade itself you do not restore anything (v0.9.3 or older: see step 10). The first start converts the category rules, and an older version shows no rules after that.
   1. Open Settings > Backup/Restore and select "Create Backup".
   2. Wait for the message "Backup created successfully!". If a message says that the backup failed or is incomplete, do not rely on this backup. The Tasks page shows the reason.
   3. Download the backup from the list on the same page, and keep the file outside the data directory.
2. **Copy the data directory too, if you track instruments or EPS values, or if you have v0.11.0 or older.** The backup does not contain everything about instruments (see step 3). In v0.11.0 or older, a restore that fails can leave your data incomplete, so use the copy to go back.
   1. Find the data directory. The key `DataDir` in the config file names it. The Debian package uses `/usr/share/etna-finance/data`.
   2. Stop Etna.
   3. Copy the whole directory, with all files and subdirectories, and keep the owner of the files (`cp -a` as root does this). The file `carbon.db` alone is not enough: other files hold your attachments and can hold your latest changes.
3. **To go back to the old version, use the backup or the copy.** Both ways lose everything that you entered after you made them.
   - With the backup: install the old version, open Settings > Backup/Restore, select "Upload & Restore" and choose the file. This also loses the type and the exchange of your instruments, and all EPS values, because backups of v0.11.4 or older do not contain them. A backup of the new version does not work in v0.11.4 or older.
   - With the copy: stop Etna, move the current data directory away, and put the whole copy in its place with the same owner of the files. Then install the old version.
4. **The category rules are now part of the categories.** Etna moves your patterns into their categories. To edit them, open a category under Settings > Categories and select the tab "Rules". The names and priorities of the rules are gone.
5. **A transaction that matches two categories no longer gets a category from the rules.** Before, the priority decided. Now the import preview marks the row with "Conflict", names both categories and their patterns, and does not select the row. Etna imports it only if you select it, and then without a category. Correct the patterns so that only one category matches. For transactions that are already in Etna, then use "Re-apply rules" under Settings > Categories.
6. **Etna deletes the rules of categories that no longer exist.** The log of the first start names their patterns in a warning, so that you can add them to another category. The log level `error` hides this warning.
7. **Expense categories now match only expenses, and income categories match only income.** If a rule gave an expense category to income, or the other way round, add its pattern to a category of the correct type.
8. **You can still restore a backup of an older version.** Etna then converts its category rules in the same way. It leaves out the rules of categories that are not in the backup, and names their patterns in a warning in the log. This restore also loses the type and the exchange of your instruments, and all EPS values, because the older backup does not contain them. A backup of v0.9.3 or older also loses the price history. Backups of the new version keep all of these, so make a new backup after the upgrade.
9. **Exchange rates now come from Frankfurter by default, without an API key.** The stored rates stay, unless you have v0.9.3 or older (see step 10). To keep Massive as the source, set `MarketDataImporters.FXProvider: massive` in the config file, or the environment variable `ETNA_MARKETDATAIMPORTERS_FXPROVIDER=massive`. Stock data still comes from Massive.
10. **From v0.9.3 or older, Etna no longer shows your stored stock prices and exchange rates.** Version v0.10.0 changed how Etna stores them, and it does not convert the old ones. To get the exchange rates back, restore your backup in the new version before you enter anything new. The backup does not bring the prices back: the task "Financial backfill (1 year)" on the Tasks page downloads the prices of the last year again.

### From v0.10.3 or older

The sections above also apply to you.

1. **Other devices can no longer reach Etna if `Server.BindIp` is not set.** The main server now listens on `127.0.0.1` only. To reach it from other devices, set `Server.BindIp` to one specific IP address of the server, or use `Auth.Method: proxy`. Etna starts without an error in this case, so check this first. The server for metrics and health checks does not change: it still listens on all network interfaces on port 9090, unless you set `Observability.BindIp`.
2. **Etna does not start with `Auth.Enabled: true`.** The login with user name and password is gone. Delete the key. Then set `Auth.Method` to `proxy` behind a reverse proxy that checks the user, or to `none` for no login. This also applies to the environment variable `ETNA_AUTH_ENABLED`.
3. **Etna does not start with `Server.BindIp: 0.0.0.0` or `::` and the method `none`.** Set one specific IP address, or use `proxy`. The only host name allowed is `localhost`.
4. **You can delete the directory `sessions` in the data directory.** Etna no longer uses it.
5. **You can delete the keys `DefaultUser`, `HashKey`, `BlockKey` and `UserStore`.** Etna ignores them.
6. **The Debian package now keeps your edited `/etc/etna-finance/config.yaml`.** During this upgrade, `dpkg` may ask which version of the file you want. Choose your own version to keep your settings, and check it against this list.

The changes in this list leave your accounts, entries and all other data as they are. Only the section above changes data: your category rules and, from v0.9.3 or older, the stock prices and exchange rates.

## DEV

### requisites
* golang runtime [https://go.dev/doc/install](https://go.dev/doc/install)
* npm

### Starting the backend

```
go run main.go start
```

Runs without a config file using built-in defaults (auth method `none`, no login, on `127.0.0.1`). Optional: copy `zarf/pkg/deb-config.yaml` to `config.yaml` and customize.

There is a convenient make target `make run`: it starts the backend with the dev config
`zarf/localdata/config.yaml` and keeps the DB and other data in `zarf/localdata/data`.


### Starting the frontend
```
cd webui
npm run dev
```

To develop with the auth method `proxy`, Vite plays the proxy. `DEV_USER` is the user name that it sends:
```
ETNA_AUTH_METHOD=proxy ETNA_AUTH_PROXYHEADER_TRUSTEDPROXIES_0=127.0.0.1 make run
cd webui && DEV_USER=alice npm run dev
```
Without `DEV_USER`, the page shows the notice for a user who is not signed in.

### Install sample content
While the backend is up and running (localhost:8085), run:
```
go run ./zarf/sampleData
```
This installs sample content. It works only with the auth method `none` (default). To fill a setup with `proxy`, install the content with `none` first, and then switch the method.
