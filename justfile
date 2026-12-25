set shell := ["mise", "exec", "--", "bash", "-euo", "pipefail", "-c"]

govulncheck := "golang.org/x/vuln/cmd/govulncheck@v1.10.0"
oasdiff := "github.com/oasdiff/oasdiff@v1.42.0"

[private]
default:
    @just --list

[doc("Install the dependencies (run `mise install` first)")]
setup:
    pnpm --dir console install --frozen-lockfile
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

[doc("Regenerate openapi.json from the Go types and the console's types from it")]
gen:
    go run ./cmd/inbox openapi > openapi.json.new
    mv openapi.json.new openapi.json
    pnpm --dir console types

[doc("Format Go and the console in place")]
fmt:
    golangci-lint fmt
    pnpm --dir console fmt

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

[doc("Ask Chrome again what it shows of random pages, for the test of hidden text")]
browser-pages:
    mise exec -- node internal/mail/testdata/browser.mjs 750 1

[private]
evaluation-write file:
    #!/usr/bin/env -S mise exec -- bash
    set -euo pipefail
    dir="$(mktemp -d)"
    trap 'rm -rf "$dir"' EXIT
    version="$(git describe --tags --always 2>/dev/null || echo dev)"
    commit="$(git rev-parse --short HEAD 2>/dev/null || true)"
    if [ -n "$commit" ] && [ -n "$(git status --porcelain -- . ':!docs/evaluation.md')" ]; then commit="$commit with changes not yet committed"; fi
    go build -ldflags "-X main.version=$version" -o "$dir/" ./cmd/inbox ./cmd/inbox-scenarios
    "$dir/inbox-scenarios" evaluation --inbox "$dir/inbox" --commit "$commit" > "$dir/evaluation.md"
    mv "$dir/evaluation.md" {{quote(file)}}

[private]
console:
    pnpm --dir console build

[doc("Lint and test Go, the console and the workflows")]
check: go-check console-check workflow-check

[private]
go-check:
    @files="$(gofmt -l ./cmd ./internal ./samples ./scenarios)"; if [ -n "$files" ]; then echo "$files"; echo "run: just fmt"; exit 1; fi
    go vet ./...
    golangci-lint run
    go test -race -count=1 ./...

[private]
console-check:
    pnpm --dir console check
    pnpm --dir console typecheck
    pnpm --dir console test

[private]
workflow-check:
    actionlint
    zizmor --offline --no-progress .github/workflows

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

[doc("check, plus the scenarios, the build, generated files, the evaluation, tidy go.mod and known vulnerabilities, as CI runs it")]
check-ci: check scenarios gen-check evaluation-check build
    go mod tidy -diff
    go run {{govulncheck}} ./...

[doc("Fail if generated files differ from their sources")]
gen-check:
    #!/usr/bin/env -S mise exec -- bash
    set -euo pipefail
    before="$(mktemp -d)"
    trap 'rm -rf "$before"' EXIT
    cp openapi.json console/src/schema.d.ts "$before"
    just gen > /dev/null
    diff -q "$before/openapi.json" openapi.json && diff -q "$before/schema.d.ts" console/src/schema.d.ts || { echo "commit the result of: just gen" >&2; exit 1; }

[doc("Fail if docs/evaluation.md is not what the server does now; the line with the date and the version does not count")]
evaluation-check:
    #!/usr/bin/env -S mise exec -- bash
    set -euo pipefail
    dir="$(mktemp -d)"
    trap 'rm -rf "$dir"' EXIT
    just evaluation-write "$dir/evaluation.md" > /dev/null
    diff <(grep -v '^Run on ' docs/evaluation.md) <(grep -v '^Run on ' "$dir/evaluation.md") || { echo "commit the result of: just evaluation" >&2; exit 1; }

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
