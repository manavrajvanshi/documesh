# DocuMesh Makefile
# Codename: PaperTrail

CLUSTER_NAME    := documesh-local
IMAGE_REGISTRY  := localhost:5001
IMAGE_TAG       ?= dev
NAMESPACE       := documesh
KUSTOMIZE_BASE  := deploy/k8s/overlays/local
EASTER_EGGS_ENABLED ?= true
HOSTS_LINE      := 127.0.0.1 documesh.local grafana.documesh.local minio.documesh.local jaeger.documesh.local logs.documesh.local

.PHONY: help deploy clean cluster-up cluster-down build-images push-images deploy-local undeploy \
        migrate seed print-access hosts-install hosts-uninstall logs test test-integration test-functional lint eggs

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-20s\033[0m %s\n", $$1, $$2}'

deploy: ## Create cluster, deploy the app, migrate, and seed
	$(MAKE) cluster-up
	$(MAKE) deploy-local
	$(MAKE) migrate
	$(MAKE) seed
	$(MAKE) print-access

clean: ## Destroy cluster and local registry
	$(MAKE) cluster-down

## ── Cluster ──────────────────────────────────────────────────────────────────

cluster-up: ## Create kind cluster + install ingress-nginx
	@echo "→ Creating kind cluster '$(CLUSTER_NAME)' ..."
	kind create cluster --name $(CLUSTER_NAME) --config deploy/kind-config.yaml || true
	@echo "→ Installing ingress-nginx ..."
	kubectl apply -f https://raw.githubusercontent.com/kubernetes/ingress-nginx/main/deploy/static/provider/kind/deploy.yaml
	kubectl wait --namespace ingress-nginx \
	  --for=condition=ready pod \
	  --selector=app.kubernetes.io/component=controller \
	  --timeout=90s
	@echo "→ Creating local registry ..."
	docker run -d --restart=always -p "5001:5000" --name "$(CLUSTER_NAME)-registry" registry:2 2>/dev/null || true
	docker network connect "kind" "$(CLUSTER_NAME)-registry" 2>/dev/null || true
	@echo "✓ Cluster ready."

cluster-down: ## Destroy kind cluster and local registry
	kind delete cluster --name $(CLUSTER_NAME)
	docker rm -f $(CLUSTER_NAME)-registry 2>/dev/null || true

## ── Images ───────────────────────────────────────────────────────────────────

build-images: ## Build all Docker images
	docker build -t $(IMAGE_REGISTRY)/documesh-api:$(IMAGE_TAG) -f backend/Dockerfile.api backend/
	docker build -t $(IMAGE_REGISTRY)/documesh-worker:$(IMAGE_TAG) -f backend/Dockerfile.worker backend/
	docker build -t $(IMAGE_REGISTRY)/documesh-provisioner:$(IMAGE_TAG) -f backend/Dockerfile.provisioner backend/
	docker build -t $(IMAGE_REGISTRY)/documesh-ocr:$(IMAGE_TAG) -f backend/Dockerfile.ocr backend/
	docker build \
	  --build-arg VITE_API_BASE=/api/v1 \
	  --build-arg VITE_EASTER_EGGS=$(EASTER_EGGS_ENABLED) \
	  -t $(IMAGE_REGISTRY)/documesh-frontend:$(IMAGE_TAG) frontend/

push-images: build-images ## Push images to local registry
	docker push $(IMAGE_REGISTRY)/documesh-api:$(IMAGE_TAG)
	docker push $(IMAGE_REGISTRY)/documesh-worker:$(IMAGE_TAG)
	docker push $(IMAGE_REGISTRY)/documesh-provisioner:$(IMAGE_TAG)
	docker push $(IMAGE_REGISTRY)/documesh-ocr:$(IMAGE_TAG)
	docker push $(IMAGE_REGISTRY)/documesh-frontend:$(IMAGE_TAG)

redeploy-frontend: ## Rebuild, push, and rollout frontend only
	docker build \
	  --build-arg VITE_API_BASE=/api/v1 \
	  --build-arg VITE_EASTER_EGGS=$(EASTER_EGGS_ENABLED) \
	  -t $(IMAGE_REGISTRY)/documesh-frontend:$(IMAGE_TAG) frontend/
	docker push $(IMAGE_REGISTRY)/documesh-frontend:$(IMAGE_TAG)
	kubectl rollout restart deployment/frontend -n $(NAMESPACE)
	kubectl rollout status deployment/frontend -n $(NAMESPACE) --timeout=120s
	@echo "✓ Frontend redeployed. Hard-refresh http://documesh.local if needed."

## ── Deploy ───────────────────────────────────────────────────────────────────

deploy-local: push-images ## Deploy to local kind cluster
	kubectl create namespace $(NAMESPACE) --dry-run=client -o yaml | kubectl apply -f -
	DEPLOY_STAMP=$$(date -u +%Y-%m-%dT%H:%M:%SZ); \
	kubectl kustomize $(KUSTOMIZE_BASE) \
	  | sed "s/DEPLOY_STAMP/$$DEPLOY_STAMP/g" \
	  | kubectl apply -f -
	@if [ "$(EASTER_EGGS_ENABLED)" = "true" ]; then \
	  kubectl patch configmap app-config -n $(NAMESPACE) --type merge -p '{"data":{"EASTER_EGGS_ENABLED":"true"}}'; \
	fi
	kubectl rollout status deployment/api -n $(NAMESPACE) --timeout=120s
	kubectl rollout status deployment/ocr -n $(NAMESPACE) --timeout=120s
	kubectl rollout status deployment/ollama -n $(NAMESPACE) --timeout=900s
	@echo "✓ Deployed."

undeploy: ## Remove app resources from cluster (keeps kind cluster)
	kubectl delete -k $(KUSTOMIZE_BASE) --ignore-not-found

## ── Database ─────────────────────────────────────────────────────────────────

migrate: ## Run DB migration Jobs (control + shared + dedicated demo data planes)
	kubectl create -f deploy/k8s/jobs/migrate-control.yaml -n $(NAMESPACE) --dry-run=client -o yaml | kubectl apply -f -
	kubectl wait --for=condition=complete job/migrate-control -n $(NAMESPACE) --timeout=120s
	kubectl create -f deploy/k8s/jobs/migrate-dataplane-shared.yaml -n $(NAMESPACE) --dry-run=client -o yaml | kubectl apply -f -
	kubectl wait --for=condition=complete job/migrate-dataplane-shared -n $(NAMESPACE) --timeout=120s
	kubectl create -f deploy/k8s/jobs/migrate-dataplane-dedicated-demo.yaml -n $(NAMESPACE) --dry-run=client -o yaml | kubectl apply -f -
	kubectl wait --for=condition=complete job/migrate-dataplane-dedicated-demo -n $(NAMESPACE) --timeout=120s
	@echo "✓ Migrations complete."

seed: ## Seed demo user (control) + sample document (data plane)
	kubectl create -f deploy/k8s/jobs/seed.yaml -n $(NAMESPACE) --dry-run=client -o yaml | kubectl apply -f -
	kubectl wait --for=condition=complete job/seed -n $(NAMESPACE) --timeout=60s
	@echo "✓ Seeded demo user alan@turing"

reembed: ## Re-chunk and re-embed all ready documents (run after embedding changes)
	kubectl delete job reembed -n $(NAMESPACE) --ignore-not-found
	kubectl create -f deploy/k8s/jobs/reembed.yaml -n $(NAMESPACE) --dry-run=client -o yaml | kubectl apply -f -
	kubectl wait --for=condition=complete job/reembed -n $(NAMESPACE) --timeout=600s
	@echo "✓ Re-embedded document corpus"

## ── Access ───────────────────────────────────────────────────────────────────

print-access: ## Print local URLs and optional /etc/hosts hint
	@echo ""
	@echo "✓ DocuMesh is up:"
	@echo "  App:     http://documesh.local"
	@echo "  Grafana: http://grafana.documesh.local"
	@echo "  MinIO:   http://minio.documesh.local"
	@echo "  Jaeger:  http://jaeger.documesh.local"
	@echo "  Logs:    http://logs.documesh.local"
	@echo ""
	@echo "If those hostnames do not resolve, add this line to /etc/hosts:"
	@echo "  $(HOSTS_LINE)"
	@echo ""

## ── Hosts (optional, manual) ─────────────────────────────────────────────────

hosts-install: ## (Optional) Add documesh.local entries to /etc/hosts — requires sudo
	@if grep -q 'documesh\.local' /etc/hosts 2>/dev/null; then \
	  echo "✓ /etc/hosts already has documesh.local entries"; \
	else \
	  echo "→ Adding documesh.local to /etc/hosts (sudo required)"; \
	  echo "$(HOSTS_LINE)" | sudo tee -a /etc/hosts >/dev/null; \
	  echo "✓ /etc/hosts updated"; \
	fi

hosts-uninstall: ## (Optional) Remove documesh.local entries from /etc/hosts — requires sudo
	@if grep -q 'documesh\.local' /etc/hosts 2>/dev/null; then \
	  echo "→ Removing documesh.local from /etc/hosts (sudo required)"; \
	  if [ "$$(uname)" = "Darwin" ]; then \
	    sudo sed -i '' '/documesh\.local/d' /etc/hosts; \
	  else \
	    sudo sed -i '/documesh\.local/d' /etc/hosts; \
	  fi; \
	  echo "✓ /etc/hosts cleaned"; \
	else \
	  echo "✓ No documesh.local entries in /etc/hosts"; \
	fi

logs: ## Stream API logs
	kubectl logs -f deployment/api -n $(NAMESPACE)

## ── Dev ──────────────────────────────────────────────────────────────────────

test: ## Run backend unit tests and frontend tests
	cd backend && go vet ./... && go test ./...
	cd frontend && npm test

test-integration: ## Run backend integration tests (requires Docker)
	cd backend && go test -tags=integration -count=1 ./test/integration/...

test-functional: ## Run post-deploy API smoke tests
	cd backend && go test -tags=functional -count=1 ./test/functional/...

lint: ## Run linters
	cd backend && go vet ./...
	cd frontend && npm run lint

## ── Fun ──────────────────────────────────────────────────────────────────────

eggs: ## 🥚 Print easter egg spoilers + a random one-liner
	@cat docs/EGGS.md | head -30
	@echo ""
	@echo "── Today's one-liner ──"
	@awk 'BEGIN{srand()} {line[NR]=$$0} END{if (NR > 0) print line[int(rand()*NR)+1]; else print "The indexes need a breather."}' backend/internal/copy/oneliners.txt
