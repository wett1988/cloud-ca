# cloud-ca: первичная настройка и развёртывание проектов

Практическое руководство по `cloud-ca` — CLI для Cloud.ru Container Apps.

`cloud-ca` не собирает и не пушит образы. Он отвечает за:

- создание Container App;
- идемпотентный `apply` изменений;
- публикацию новых ревизий;
- custom domains;
- статус, логи, start/stop/delete;
- поиск сертификатов в Certificate Manager;
- логин в Artifact Registry для build/push.

Сборка и push остаются в Podman, Docker или CI.

## Содержание

1. [Разовая настройка](#1-разовая-настройка)
2. [Профиль cloud-ca](#2-профиль-cloud-ca)
3. [Манифест](#3-манифест)
4. [Первичное развёртывание](#4-первичное-развёртывание)
5. [Домен и DNS](#5-домен-и-dns)
6. [Развёртывание другого проекта](#6-развёртывание-другого-проекта)
7. [Обычный цикл обновления](#7-обычный-цикл-обновления)
8. [CI](#8-ci)
9. [Откат](#9-откат)
10. [Частые ошибки](#10-частые-ошибки)
11. [Чеклист нового проекта](#11-чеклист-нового-проекта)
12. [Справочник команд](#12-справочник-команд)

---

## 1. Разовая настройка

### 1.1. Проект Cloud.ru и сервисный аккаунт

Нужен проект Cloud.ru и сервисный аккаунт с ролями:

| Роль | Зачем |
|---|---|
| `serverless-containers.admin` | создание, изменение, удаление контейнера, ревизии, домены, логи |
| `ar.registry.editor` | push/pull образов в Artifact Registry |
| `ccm.user` | чтение сертификатов Certificate Manager |
| `scsm.user` | чтение секретов Secret Management |

Ключи сервисного аккаунта: `Key ID` и `Key Secret`.

### 1.2. Artifact Registry

Создайте реестр и репозиторий в консоли Cloud.ru. `cloud-ca` умеет логиниться и печатать URI образа, но не создаёт реестры.

Проверка:

```bash
cloud-ca registry image --tag v1
# <registry>.cr.cloud.ru/<repository>:v1
```

### 1.3. Secret Management

Создайте секреты в консоли. Если секрет лежит в папке, используйте полный путь:

```text
myapp/database-url
myapp/app-key
```

Сервисному аккаунту нужен `scsm.user` на секреты или проект.

### 1.4. Certificate Manager

Для кастомного домена нужен сертификат:

- managed Let's Encrypt — если домен делегирован в Evolution DNS;
- импортированный сертификат — если DNS остаётся у регистратора.

Проверка:

```bash
cloud-ca cert list
cloud-ca cert list --domain app.example.com
cloud-ca cert get --name app-example-com
```

`cloud-ca` не выпускает сертификаты, но умеет находить их по имени и подставлять `certificateId`.

---

## 2. Профиль cloud-ca

Файл `~/.config/cloud-ca/config.yaml`, права `600`:

```yaml
default:
  projectId: 00000000-0000-0000-0000-000000000000
  keyId: ...
  keySecret: ...
  registry: <registry>.cr.cloud.ru
  repository: myapp
```

```bash
chmod 600 ~/.config/cloud-ca/config.yaml
cloud-ca auth check
cloud-ca auth whoami
```

Для второго проекта добавьте отдельный профиль:

```yaml
project2:
  projectId: ...
  keyId: ...
  keySecret: ...
  registry: ...
  repository: ...
```

Использование:

```bash
cloud-ca --profile project2 app status -f cloud-ca.yaml
CLOUDRU_PROFILE=project2 cloud-ca app apply -f cloud-ca.yaml
```

Приоритет настроек:

```text
флаги > env > профиль
```

Поддерживаемые env-переменные:

```text
CLOUDRU_PROFILE
CLOUDRU_PROJECT_ID
CLOUDRU_KEY_ID
CLOUDRU_KEY_SECRET
CLOUDRU_REGISTRY
CLOUDRU_REPOSITORY
```

---

## 3. Манифест

### 3.1. Пример

```yaml
apiVersion: cloud-ca/v1
kind: ContainerApp

metadata:
  name: myapp
  description: My App

spec:
  image: <registry>.cr.cloud.ru/myapp:v1
  containerName: myapp
  port: 8080
  public: true
  privileged: false

  resources:
    cpu: "0.1"
    memory: 256Mi

  scaling:
    min: 0
    max: 1
    idleTimeout: 120s
    requestTimeout: 60s
    rule:
      type: concurrency
      soft: 8
      hard: 0

  probe:
    liveness:
      http:
        path: /up
        port: 8080
      initialDelaySeconds: 10
      periodSeconds: 10
      timeoutSeconds: 3
      failureThreshold: 3

  env:
    APP_ENV: production
    APP_URL: https://app.example.com

  secrets:
    DATABASE_URL: myapp/database-url
    APP_KEY: myapp/app-key

  domains:
    - domain: app.example.com
      certificateName: app-example-com
```

### 3.2. Поля и значения по умолчанию

| Поле | По умолчанию | Комментарий |
|---|---|---|
| `spec.image` | — | обязателен для `apply` |
| `spec.containerName` | имя приложения или `<name>-app` | имя процесса внутри pod |
| `spec.port` | `8080` | зарезервированы `1–1024`, `8008`, `8012`, `8013`, `8022`, `8112`, `9090–9092` |
| `spec.public` | `true` | публичный URL |
| `spec.privileged` | `false` | только при создании |
| `spec.resources.cpu` | `0.1` | |
| `spec.resources.memory` | `256Mi` | |
| `spec.scaling.min` | `0` | масштабирование до нуля |
| `spec.scaling.max` | `1` | |
| `spec.scaling.idleTimeout` | `1800s` | для экономии ставьте `120s` |
| `spec.scaling.requestTimeout` | `600s` | |
| `spec.scaling.rule` | concurrency `100/0` | |
| `spec.probe` | нет | только HTTP, только при создании |
| `spec.env` | нет | если указан, заменяет env целиком |
| `spec.secrets` | нет | имена/пути секретов, не значения |
| `spec.domains` | нет | если указан, это полный список доменов |

### 3.3. Важные правила

- В манифесте только **имена/пути** секретов, без значений.
- Если секрет в папке: `myapp/database-url`.
- `probe` и `privileged` меняются только пересозданием контейнера.
- Если `env` или `domains` не указаны, `apply` сохраняет текущие значения.
- Чтобы очистить env или домены, укажите `env: {}` или `domains: []`.

---

## 4. Первичное развёртывание

### 4.1. Сборка и push

`cloud-ca` не собирает образы. Используйте Podman/Docker/CI.

```bash
TAG="$(date +%Y%m%d-%H%M)-$(git rev-parse --short HEAD)"
IMAGE=$(cloud-ca registry image --tag "$TAG")

cloud-ca registry login
podman build --platform linux/amd64 -t "$IMAGE" -f Containerfile .
podman push "$IMAGE"
```

Для Docker:

```bash
cloud-ca registry login --engine docker
docker build --platform linux/amd64 -t "$IMAGE" -f Containerfile .
docker push "$IMAGE"
```

Образ должен быть `linux/amd64`.

### 4.2. Dry-run

```bash
cloud-ca app apply -f cloud-ca.yaml --dry-run
```

Показывает diff и не делает POST/PATCH. Значения env скрыты, выводятся только имена и `(secret)`.

### 4.3. Apply

```bash
cloud-ca app apply -f cloud-ca.yaml --image "$IMAGE"
```

Или, если образ уже в манифесте:

```bash
cloud-ca app apply -f cloud-ca.yaml
```

По умолчанию `apply` ждёт статус `running`. Отключить:

```bash
cloud-ca app apply -f cloud-ca.yaml --wait=false
```

### 4.4. Проверка

```bash
cloud-ca app status -f cloud-ca.yaml
cloud-ca app logs -f cloud-ca.yaml
cloud-ca app logs -f cloud-ca.yaml --system
```

```bash
curl -I https://<name>.containerapps.ru/up
```

---

## 5. Домен и DNS

1. В DNS создайте CNAME:

   ```text
   app.example.com CNAME myapp.containerapps.ru
   ```

2. Сертификат должен существовать в Certificate Manager.
3. Домен можно указать в манифесте и сделать `apply`:

   ```yaml
   domains:
     - domain: app.example.com
       certificateName: app-example-com
   ```

   Или добавить точечно:

   ```bash
   cloud-ca app domain add -f cloud-ca.yaml \
     --domain app.example.com \
     --certificate-name app-example-com
   ```

4. Укажите `APP_URL`:

   ```yaml
   env:
     APP_URL: https://app.example.com
   ```

5. Примените и проверьте:

   ```bash
   cloud-ca app apply -f cloud-ca.yaml
   curl -I https://app.example.com/
   ```

### Если DNS ещё указывает на старый хост

- проверьте CNAME и TTL;
- старые A-записи могут кэшироваться до истечения TTL;
- для проверки в обход кэша используйте `curl --resolve`;
- 502 от nginx часто означает, что трафик ещё идёт на старый хост.

---

## 6. Развёртывание другого проекта

### Вариант 1: отдельный профиль

```yaml
project2:
  projectId: ...
  keyId: ...
  keySecret: ...
  registry: ...
  repository: ...
```

```bash
cloud-ca --profile project2 auth check
cloud-ca --profile project2 app apply -f cloud-ca.yaml --dry-run
cloud-ca --profile project2 app apply -f cloud-ca.yaml
```

### Вариант 2: env-переменные в CI

```bash
export CLOUDRU_KEY_ID=...
export CLOUDRU_KEY_SECRET=...
export CLOUDRU_PROJECT_ID=...
export CLOUDRU_REGISTRY=...
export CLOUDRU_REPOSITORY=...

cloud-ca auth check
cloud-ca app apply -f cloud-ca.yaml --image "$IMAGE"
```

Env имеет приоритет над профилем — удобно для GitHub Actions/GitVerse CI.

### Несколько репозиториев в одном проекте

Переопределяйте значения:

```bash
cloud-ca registry image --tag v1 --registry ... --repository ...
```

Или заведите отдельный профиль на каждый репозиторий.

---

## 7. Обычный цикл обновления

```bash
TAG="$(date +%Y%m%d-%H%M)-$(git rev-parse --short HEAD)"
IMAGE=$(cloud-ca registry image --tag "$TAG")

cloud-ca registry login
podman build --platform linux/amd64 -t "$IMAGE" -f Containerfile .
podman push "$IMAGE"

cloud-ca app apply -f cloud-ca.yaml --image "$IMAGE"
cloud-ca app status -f cloud-ca.yaml
cloud-ca app logs -f cloud-ca.yaml
```

Если меняются только env/масштабирование/домены — правьте манифест и делайте `apply` без `--image`.

---

## 8. CI

Пример GitHub Actions:

```yaml
name: Deploy

on:
  workflow_dispatch:

jobs:
  deploy:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4

      - uses: actions/setup-go@v5
        with:
          go-version: '1.25.x'

      - name: Install cloud-ca
        run: |
          go install github.com/wett1988/cloud-ca/cmd/cloud-ca@latest
          echo "$(go env GOPATH)/bin" >> "$GITHUB_PATH"

      - name: Build and push
        env:
          CLOUDRU_KEY_ID: ${{ secrets.CLOUDRU_KEY_ID }}
          CLOUDRU_KEY_SECRET: ${{ secrets.CLOUDRU_KEY_SECRET }}
          CLOUDRU_PROJECT_ID: ${{ secrets.CLOUDRU_PROJECT_ID }}
          CLOUDRU_REGISTRY: ${{ vars.CLOUDRU_REGISTRY }}
          CLOUDRU_REPOSITORY: ${{ vars.CLOUDRU_REPOSITORY }}
        run: |
          IMAGE=$(cloud-ca registry image --tag "$GITHUB_SHA")
          cloud-ca registry login --engine docker
          docker build --platform linux/amd64 -t "$IMAGE" .
          docker push "$IMAGE"
          echo "IMAGE=$IMAGE" >> "$GITHUB_ENV"

      - name: Apply
        env:
          CLOUDRU_KEY_ID: ${{ secrets.CLOUDRU_KEY_ID }}
          CLOUDRU_KEY_SECRET: ${{ secrets.CLOUDRU_KEY_SECRET }}
          CLOUDRU_PROJECT_ID: ${{ secrets.CLOUDRU_PROJECT_ID }}
        run: |
          cloud-ca app apply -f cloud-ca.yaml --image "$IMAGE" --wait=true
```

Не передавайте `--key-secret` в командной строке CI — используйте env/secrets.

---

## 9. Откат

Отдельной команды rollback пока нет. Откат — повторный `apply` с предыдущим образом:

```bash
cloud-ca app apply -f cloud-ca.yaml --image <previous-tag-or-digest>
```

Предыдущие ревизии остаются в Cloud.ru, но трафик идёт на последнюю успешную. Для отката подставьте старый digest через `--image`.

---

## 10. Частые ошибки

| Симптом | Причина | Решение |
|---|---|---|
| 502/nginx на домене | DNS указывает на старый хост | проверьте CNAME, TTL, кэш |
| `certificateName` не найден | сертификат в другом проекте или другое имя | `cloud-ca cert list`, используйте `certificateId` |
| Секрет не читается | неверный путь или нет `scsm.user` | полный путь `folder/name`, проверить права |
| Ссылки ведут на системный домен | неверный `APP_URL` | укажите `https://<домен>` |
| Дорого/долгий холодный старт | `idleTimeout` по умолчанию 1800s, `min=0` | `idleTimeout: 120s`, при необходимости `min: 1` |
| Не меняется probe/privileged | immutable после создания | удалить и создать контейнер заново |
| Образ не подходит | не `linux/amd64` | собрать с `--platform linux/amd64` |
| `apply` не убирает env/домен | блок не указан — значения сохраняются | `env: {}` или `domains: []` |
| `stop`/`delete` не работают | нет подтверждения | добавьте `--yes` |
| Внешняя БД недоступна | Cloud.ru не имеет приватной сети к внешней БД | публичный порт + TLS, либо прокси/другая БД |

---

## 11. Чеклист нового проекта

```text
[ ] проект Cloud.ru и сервисный аккаунт с ролями
[ ] профиль ~/.config/cloud-ca/config.yaml (chmod 600)
[ ] cloud-ca auth check
[ ] репозиторий в Artifact Registry
[ ] секреты в Secret Management + scsm.user
[ ] сертификат в Certificate Manager + ccm.user
[ ] cloud-ca.yaml
[ ] cloud-ca app apply --dry-run
[ ] cloud-ca app apply
[ ] CNAME на <name>.containerapps.ru
[ ] APP_URL = https://<домен>
[ ] проверка /up и логина
[ ] CI: build/push + cloud-ca app apply
```

---

## 12. Справочник команд

```bash
cloud-ca auth check
cloud-ca auth whoami

cloud-ca app apply -f cloud-ca.yaml --dry-run
cloud-ca app apply -f cloud-ca.yaml
cloud-ca app apply -f cloud-ca.yaml --image <image>
cloud-ca app apply -f cloud-ca.yaml --wait=false

cloud-ca app status -f cloud-ca.yaml
cloud-ca app status -f cloud-ca.yaml --json

cloud-ca app logs -f cloud-ca.yaml
cloud-ca app logs -f cloud-ca.yaml --system --tail 200

cloud-ca app domain add -f cloud-ca.yaml --domain app.example.com --certificate-name app-example-com
cloud-ca app domain remove -f cloud-ca.yaml --domain app.example.com
cloud-ca app domain list -f cloud-ca.yaml

cloud-ca app start -f cloud-ca.yaml
cloud-ca app stop -f cloud-ca.yaml --yes
cloud-ca app delete -f cloud-ca.yaml --yes

cloud-ca cert list
cloud-ca cert list --domain app.example.com
cloud-ca cert get --name app-example-com

cloud-ca registry image --tag v1
cloud-ca registry login
cloud-ca registry login --engine docker
```

### Коды выхода

| Код | Значение |
|---|---|
| 0 | успех или `no changes` |
| 2 | ошибка манифеста/валидации |
| 3 | auth/project |
| 4 | ошибка Cloud.ru API |
| 5 | таймаут ожидания |

### Где смотреть справку

```bash
cloud-ca --help
cloud-ca app --help
cloud-ca app apply --help
cloud-ca registry --help
```
