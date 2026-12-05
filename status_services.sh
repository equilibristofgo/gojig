#!/usr/bin/env bash

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
[ -f "${SCRIPT_DIR}/.env" ] && set -a && source "${SCRIPT_DIR}/.env" && set +a

SLM_ENDPOINT="${SLM_ENDPOINT:-http://localhost:8000/v3/chat/completions}"
SLM_MODEL="${SLM_MODEL:-qwen2.5-coder:7b}"
CLEF_ENDPOINT="${CLEF_ENDPOINT:-slm}"
EMBEDDINGS_ENDPOINT="${EMBEDDINGS_ENDPOINT:-http://localhost:8005/v3/embeddings}"

SLM_MODELS_URL="${SLM_ENDPOINT%/chat/completions}/models"
EMB_MODELS_URL="${EMBEDDINGS_ENDPOINT%/embeddings}/models"

echo "============================================================"
echo "📊 gojig — Services Health Check"
echo "============================================================"

echo -n "1. Primary SLM (${SLM_MODEL} @ ${SLM_ENDPOINT}): "
if curl -sf "${SLM_MODELS_URL}" >/dev/null 2>&1; then
  echo "🟢 ONLINE"
else
  echo "🔴 OFFLINE"
fi

echo -n "2. Decision Router (CLEF_ENDPOINT=${CLEF_ENDPOINT}): "
case "${CLEF_ENDPOINT}" in
  ""|slm|qwen|off|disabled|none)
    echo "🟢 ROUTED TO PRIMARY SLM (0 extra VRAM)"
    ;;
  *)
    if curl -sf "${CLEF_ENDPOINT%/v1/systemone}/health" >/dev/null 2>&1; then
      echo "🟢 ONLINE"
    else
      echo "🔴 OFFLINE"
    fi
    ;;
esac

echo -n "3. Embeddings (${EMBEDDINGS_ENDPOINT}): "
if curl -sf "${EMB_MODELS_URL}" >/dev/null 2>&1; then
  echo "🟢 ONLINE"
else
  echo "⚪ OFFLINE (using pure-Go BM25/trigram fallback)"
fi
echo "============================================================"
