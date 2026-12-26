set shell := ["mise", "exec", "--", "bash", "-euo", "pipefail", "-c"]

govulncheck := "golang.org/x/vuln/cmd/govulncheck@v1.10.0"
oasdiff := "github.com/oasdiff/oasdiff@v1.42.0"

[private]
default:
    @just --list

[doc("Install the dependencies (run `mise install` first)")]
setup:
    pnpm --dir console install --frozen-lockfile
    pnpm --dir site install --frozen-lockfile
    go mod download

[doc("Run the instance and the console with reload at http://localhost:5174; Ctrl-C stops both")]
dev:
    #!/usr/bin/env -S mise exec -- bash
    set -euo pipefail
    trap 'kill $(jobs -p) 2>/dev/null || true' EXIT
    INBOX_PUBLIC_URL="http://localhost:5174" go run ./cmd/inbox &
    instance=$!
    pnpm --dir console dev &
    console=$!
    while kill -0 "$instance" 2>/dev/null && kill -0 "$console" 2>/dev/null; do sleep 1; done
    echo "just dev: one of the two stopped; see its output above" >&2
    exit 1

[doc("Run an instance full of sample mail at http://localhost:8080, or with only the use cases named: just demo shop hotel. Ctrl-C removes it")]
demo *cases: console
    #!/usr/bin/env -S mise exec -- bash
    set -euo pipefail
    dir="$(mktemp -d)"
    trap 'rm -rf "$dir"' EXIT
    go build -o "$dir/inbox" ./cmd/inbox
    "$dir/inbox" demo {{cases}}

[doc("Run the page of the project with reload at http://localhost:5175")]
site:
    pnpm --dir site dev

[doc("Take the pictures of the page again, from the console with sample mail. Needs Chrome, and just site in another terminal")]
site-pictures: build
    node site/capture.ts

[doc("Regenerate openapi.json from the Go types, and the types of the console and the clients from it")]
gen:
    go run ./cmd/inbox openapi > openapi.json.new
    mv openapi.json.new openapi.json
    pnpm --dir console types
    node clients/generate.ts

[doc("Format Go, the console and the site in place")]
fmt:
    golangci-lint fmt
    pnpm --dir console fmt
    pnpm --dir site fmt

[doc("Build the console and every program into bin/")]
build: console
    go build -trimpath -ldflags "-s -w -X main.version=$(git describe --tags --always --dirty 2>/dev/null || echo dev)" -o bin/ ./cmd/...

[doc("Play every scenario with scripted agents, and every attack: solutions pass, mistakes and shortcuts fail, the server does what each attack records")]
scenarios:
    #!/usr/bin/env -S mise exec -- bash
    set -euo pipefail
    dir="$(mktemp -d)"
    trap 'rm -rf "$dir"' EXIT
    go build -o "$dir/inbox" ./cmd/inbox
    SCENARIO_SERVER="$dir/inbox" go test -count=1 ./scenarios

[doc("Play every attack against the server as it is built now and write docs/evaluation.md")]
evaluation: (evaluation-write "docs/evaluation.md")

[doc("Count what the server as it is built now removes, holds, marks and lets through of a corpus, and write docs/measurements.md")]
corpus: (corpus-write "docs/measurements.md")

[doc("Ask Chrome again what it shows of random pages, for the test of hidden text")]
browser-pages:
    mise exec -- node internal/mail/testdata/browser.mjs 750 1

[private]
evaluation-write file: (page-write "evaluation" file)

[private]
corpus-write file: (page-write "corpus" file)

[private]
page-write command file:
    #!/usr/bin/env -S mise exec -- bash
    set -euo pipefail
    dir="$(mktemp -d)"
    trap 'rm -rf "$dir"' EXIT
    version="$(git describe --tags --always 2>/dev/null || echo dev)"
    commit="$(git rev-parse --short HEAD 2>/dev/null || true)"
    if [ -n "$commit" ] && [ -n "$(git status --porcelain -- . ':!docs/evaluation.md' ':!docs/measurements.md')" ]; then commit="$commit with changes not yet committed"; fi
    go build -ldflags "-X main.version=$version" -o "$dir/" ./cmd/inbox ./cmd/inbox-scenarios
    "$dir/inbox-scenarios" {{command}} --inbox "$dir/inbox" --commit "$commit" > "$dir/page.md"
    mv "$dir/page.md" {{quote(file)}}

[private]
console:
    pnpm --dir console build

[doc("Lint and test Go, the console, the site and the workflows")]
check: go-check console-check site-check workflow-check

[private]
go-check:
    @files="$(gofmt -l ./cmd ./internal ./samples ./scenarios)"; if [ -n "$files" ]; then echo "$files"; echo "run: just fmt"; exit 1; fi
    go vet ./...
    golangci-lint run
    go test -race -count=1 -timeout 20m ./...

[private]
console-check:
    pnpm --dir console check
    pnpm --dir console typecheck
    pnpm --dir console test

[private]
site-check:
    pnpm --dir site check
    pnpm --dir site typecheck
    pnpm --dir site build

[private]
workflow-check:
    actionlint
    zizmor --offline --no-progress .github/workflows

[doc("Check the clients and the examples: lint, types, the packages, and each against an instance on this machine with no model. Downloads the frameworks")]
clients-check: build
    #!/usr/bin/env -S mise exec -- bash
    set -euo pipefail
    dir="$(mktemp -d)"
    trap 'rm -rf "$dir"' EXIT
    just clients-build "$dir"
    pnpm --dir examples/typescript install --frozen-lockfile
    pnpm --dir examples/typescript typecheck
    (
      cd clients/typescript
      pnpm typecheck
      pnpm exec biome check --error-on-warnings . ../check ../generate.ts ../../examples/typescript
      cd ../python
      uv run --locked mypy
      uv run --locked ruff check .
      uv run --locked ruff check --ignore ANN,INP001,S106,T201 ../../examples/python
      uv run --locked ruff format --check . ../../examples/python
    )
    mkdir "$dir/app"
    npm install --silent --prefix "$dir/app" "$dir"/afluem-inbox-*.tgz
    (cd "$dir/app" && node --input-type=module --eval 'import { Client, verifyWebhook } from "@afluem/inbox"; new Client({ url: "http://localhost", key: "k" }).me; verifyWebhook.call')
    (cd "$dir/app" && uv run --no-project --isolated --with "$(ls "$dir"/afluem_inbox-*.whl)" python -c 'from afluem_inbox import Client, verify_webhook')
    node clients/check/run.ts clients
    node clients/check/run.ts examples

[doc("Build the packages of both clients into a folder")]
clients-build folder:
    #!/usr/bin/env -S mise exec -- bash
    set -euo pipefail
    mkdir -p {{quote(folder)}}
    folder="$(cd {{quote(folder)}} && pwd)"
    cd clients/typescript
    pnpm install --frozen-lockfile
    rm -rf dist
    pnpm build
    pnpm pack --pack-destination "$folder"
    cd ../python
    uv build --out-dir "$folder"

[doc("Check deploy/: the installer, the Email Worker and each cloud, with no account. Downloads the providers")]
deploy-check:
    #!/usr/bin/env -S mise exec -- bash
    set -euo pipefail
    shellcheck deploy/install.sh
    node --test deploy/cloudflare/
    tofu fmt -check -recursive deploy
    for dir in server aws gcp azure cloudflare; do
      echo "deploy/$dir"
      tofu -chdir="deploy/$dir" init -backend=false -input=false > /dev/null
      tofu -chdir="deploy/$dir" validate
      tofu -chdir="deploy/$dir" test
    done

[doc("Install the build as a service on this Linux machine, upgrade it, and check that it answers. CI runs it; it changes the machine")]
install-check: build
    #!/usr/bin/env -S mise exec -- bash
    set -euo pipefail
    dir="$(mktemp -d)"
    trap 'rm -rf "$dir"' EXIT
    tar -czf "$dir/inbox.tar.gz" -C bin inbox
    relay="smtp://user:a\$b'c%25d%22@smtp.example.com:587"
    # A network of its own, since a program of the machine may use port 80 or 443.
    sudo ip netns add inbox
    sudo ip -n inbox link set lo up
    sudo install -d /etc/systemd/system/inbox.service.d
    printf '[Service]\nNetworkNamespacePath=/run/netns/inbox\n' | sudo tee /etc/systemd/system/inbox.service.d/network.conf > /dev/null
    inside=(nsenter --net=/run/netns/inbox)
    sudo INBOX_HOSTNAME=inbox.example.com "INBOX_RELAY_URL=$relay" "${inside[@]}" deploy/install.sh --archive "$dir/inbox.tar.gz"
    started="$(systemctl show --property InvocationID --value inbox)"
    if sudo INBOX_RELAY_URL=nowhere "${inside[@]}" deploy/install.sh --archive "$dir/inbox.tar.gz"; then exit 1; fi
    sudo "INBOX_RELAY_URL=$relay" "${inside[@]}" deploy/install.sh --archive "$dir/inbox.tar.gz"
    [ "$started" != "$(systemctl show --property InvocationID --value inbox)" ]
    systemctl is-active inbox
    sudo cat "/proc/$(systemctl show --property MainPID --value inbox)/environ" | tr '\0' '\n' | grep --fixed-strings --line-regexp "INBOX_RELAY_URL=$relay" > /dev/null
    sudo "${inside[@]}" curl --fail --silent --show-error http://localhost/healthz
    sudo test -f /var/lib/inbox/secret.key

[doc("check, plus the scenarios, the build, generated files, the evaluation, the measurements, tidy go.mod and known vulnerabilities, as CI runs it")]
check-ci: check scenarios gen-check evaluation-check corpus-check build
    go mod tidy -diff
    go run {{govulncheck}} ./...

[doc("Fail if generated files differ from their sources")]
gen-check:
    #!/usr/bin/env -S mise exec -- bash
    set -euo pipefail
    before="$(mktemp -d)"
    trap 'rm -rf "$before"' EXIT
    files=(openapi.json console/src/schema.d.ts clients/typescript/src/types.ts clients/python/src/afluem_inbox/types.py)
    tar -cf - "${files[@]}" | tar -xf - -C "$before"
    just gen > /dev/null
    for file in "${files[@]}"; do
      diff -q "$before/$file" "$file" || { echo "commit the result of: just gen" >&2; exit 1; }
    done

[doc("Fail if docs/evaluation.md is not what the server does now; the line with the date and the version does not count")]
evaluation-check:
    #!/usr/bin/env -S mise exec -- bash
    set -euo pipefail
    dir="$(mktemp -d)"
    trap 'rm -rf "$dir"' EXIT
    just evaluation-write "$dir/evaluation.md" > /dev/null
    diff <(grep -v '^Run on ' docs/evaluation.md) <(grep -v '^Run on ' "$dir/evaluation.md") || { echo "commit the result of: just evaluation" >&2; exit 1; }

[doc("Fail if docs/measurements.md is not what the server does now; the line with the date and the version does not count")]
corpus-check:
    #!/usr/bin/env -S mise exec -- bash
    set -euo pipefail
    dir="$(mktemp -d)"
    trap 'rm -rf "$dir"' EXIT
    just corpus-write "$dir/measurements.md" > /dev/null
    diff <(grep -v '^Run on ' docs/measurements.md) <(grep -v '^Run on ' "$dir/measurements.md") || { echo "commit the result of: just corpus" >&2; exit 1; }

[doc("Fail on a change that breaks who uses the last release: its API, tools, settings and data. Needs the tags of the repository")]
compatibility:
    #!/usr/bin/env -S mise exec -- bash
    set -euo pipefail
    tag="$(git for-each-ref --count=1 --sort=-version:refname --format='%(refname:short)' 'refs/tags/v*')"
    [ -n "$tag" ] || { echo "no release to compare with; run: git fetch --tags" >&2; exit 1; }
    dir="$(mktemp -d)"
    trap 'rm -rf "$dir"' EXIT
    mkdir "$dir/source"
    git archive "$tag" | tar -x -C "$dir/source"
    echo "compatibility: against $tag"

    gone="$(comm -23 <(grep -oE 'INBOX_[A-Z_]+' "$dir/source/docs/configuration.md" | sort -u) <(grep -oE 'INBOX_[A-Z_]+' docs/configuration.md | sort -u))"
    [ -z "$gone" ] || { echo "settings of $tag that are gone: $gone" >&2; exit 1; }

    # A webhook is something the instance says, so its body is compared as an answer.
    said='const d = JSON.parse(fs.readFileSync(0)); for (const [name, {post}] of Object.entries(d.webhooks)) d.paths["/webhooks/" + name] = {get: {operationId: name, responses: {200: {description: name, content: post.requestBody.content}}}}; delete d.webhooks; console.log(JSON.stringify(d))'
    node -e "$said" < "$dir/source/openapi.json" > "$dir/released.json"
    node -e "$said" < openapi.json > "$dir/now.json"
    printf 'response-property-enum-value-added info\napi-operation-id-removed err\n' > "$dir/levels"
    go run {{oasdiff}} breaking "$dir/released.json" "$dir/now.json" --severity-levels "$dir/levels" --fail-on WARN --format singleline

    (cd "$dir/source" && go build -ldflags "-X main.version=$tag" -o "$dir/released" ./cmd/inbox)
    go build -o "$dir/inbox" ./cmd/inbox
    RELEASED_SERVER="$dir/released" SCENARIO_SERVER="$dir/inbox" go test -count=1 -v -run TestUpgrade ./internal/compatibility

[doc("Build the container image as inbox:dev")]
image:
    docker build -t inbox:dev .

[doc("Run an image (default inbox:dev) as compose.yaml does, then its demo, and wait until each is healthy")]
image-check image="inbox:dev":
    #!/usr/bin/env -S mise exec -- bash
    set -euo pipefail
    ids=()
    trap 'docker rm -fv "${ids[@]}" > /dev/null' EXIT
    for command in serve demo; do
      id="$(docker run -d --read-only --tmpfs /tmp --cap-drop ALL --security-opt no-new-privileges:true -v /data -p 127.0.0.1::8080 --health-interval 1s {{quote(image)}} "$command")"
      ids+=("$id")
      for _ in $(seq 1 30); do
        [ "$(docker inspect -f '{{{{.State.Health.Status}}' "$id")" = healthy ] && break
        sleep 1
      done
      curl --fail --silent --show-error "http://$(docker port "$id" 8080)/healthz" > /dev/null || { docker logs "$id" >&2; exit 1; }
      echo "image-check: $command is healthy"
    done

[doc("Check that a pull request title is a Conventional Commit; squash merge makes it the commit on main")]
title-check title:
    #!/usr/bin/env bash
    set -euo pipefail
    title={{quote(title)}}
    pattern='^(feat|fix|perf|revert|docs|build|ci|chore|refactor|test)(\([a-z0-9-]+\))?!?: [^A-Z].*$'
    if [[ ! "$title" =~ $pattern ]]; then
      echo "\"$title\" is not <type>(<scope>): <summary> with a lowercase summary" >&2; exit 1
    elif (( ${#title} > 80 )); then
      echo "\"$title\" is longer than 80 characters" >&2; exit 1
    fi
