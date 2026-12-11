#!/usr/bin/env bash
# Sobe o agente com um comando só: Ollama (se não estiver rodando) + worker.
#
#   ./worker.sh            produção: conecta na sua ponte na internet (usa .env.producao)
#   ./worker.sh local      desenvolvimento: conecta na sua ponte rodando local (usa .env)
#   ./worker.sh teste      sem API nenhuma: sobe também a ponte de teste e o chat em
#                          http://localhost:8993 (usa o .env, se existir; o token é opcional)
#
# O que ele faz, em ordem:
#   1. carrega o arquivo de config e confere o token
#   2. se o Ollama não estiver respondendo, sobe o Ollama em segundo plano
#      (com 2 vagas de cache: uma para o porteiro, outra para o agente)
#   3. confere se os modelos estão baixados
#   4. no modo teste, sobe a ponte de teste (cmd/ponte-teste) com o chat no navegador
#   5. sobe o worker; em produção, impede o Mac de dormir enquanto ele roda
#   6. ao sair (Ctrl+C), para a ponte de teste e o Ollama SE foi este script que subiu
set -euo pipefail
cd "$(dirname "$0")"

modo="${1:-producao}"
case "$modo" in
  producao|prod) arquivo=".env.producao" ;;
  local|dev)     arquivo=".env" ;;
  teste)         arquivo=".env" ;;
  *) echo "uso: ./worker.sh [producao|local|teste]"; exit 1 ;;
esac

# ---------- 1. config ----------
if [ -f "$arquivo" ]; then
  set -a
  # shellcheck disable=SC1090
  . "./$arquivo"
  set +a
elif [ "$modo" != "teste" ]; then
  echo "faltou o $arquivo (copie do .env.example e preencha)"
  exit 1
fi
if [ "$modo" = "teste" ]; then
  # A ponte de teste e o worker rodam aqui: o token só precisa ser igual nos dois.
  export AGENT_WORKER_TOKEN="${AGENT_WORKER_TOKEN:-teste-$(date +%s)-$RANDOM$RANDOM}"
  export APP_API_URL="ws://localhost:${PONTE_PORTA:-8993}/api/v1/agent/worker"
fi
if [ -z "${AGENT_WORKER_TOKEN:-}" ]; then
  echo "AGENT_WORKER_TOKEN vazio no $arquivo"
  exit 1
fi

# ---------- 2. Ollama ----------
ollama_url="${OLLAMA_URL:-http://localhost:11434}"
ollama_pid=""
ponte_pid=""

parar() {
  if [ -n "$ponte_pid" ] && kill -0 "$ponte_pid" 2>/dev/null; then
    echo "parando a ponte de teste (pid $ponte_pid)"
    kill "$ponte_pid" 2>/dev/null || true
  fi
  if [ -n "$ollama_pid" ] && kill -0 "$ollama_pid" 2>/dev/null; then
    echo "parando o Ollama que este script subiu (pid $ollama_pid)"
    kill "$ollama_pid" 2>/dev/null || true
  fi
}
trap parar EXIT

if curl -sf "$ollama_url/api/tags" >/dev/null; then
  echo "Ollama já está rodando em $ollama_url"
else
  if ! command -v ollama >/dev/null; then
    echo "o Ollama não está instalado (https://ollama.com)"
    exit 1
  fi
  mkdir -p logs
  echo "subindo o Ollama (log em logs/ollama.log)…"
  # 2 vagas: o porteiro e o agente usam prompts diferentes; com 1 vaga um tira o outro do cache
  OLLAMA_NUM_PARALLEL="${OLLAMA_NUM_PARALLEL:-2}" nohup ollama serve >>logs/ollama.log 2>&1 &
  ollama_pid=$!
  for _ in $(seq 1 30); do
    curl -sf "$ollama_url/api/tags" >/dev/null && break
    if ! kill -0 "$ollama_pid" 2>/dev/null; then
      echo "o Ollama não conseguiu subir; veja logs/ollama.log"
      exit 1
    fi
    sleep 1
  done
  if ! curl -sf "$ollama_url/api/tags" >/dev/null; then
    echo "o Ollama não respondeu em 30 s; veja logs/ollama.log"
    exit 1
  fi
  echo "Ollama no ar (pid $ollama_pid)"
fi

# ---------- 3. modelos ----------
modelos="$(curl -sf "$ollama_url/api/tags")"
precisa=("${OLLAMA_MODELO:-qwen3:4b-instruct}")
if [ "${CONHECIMENTO_MODO:-completo}" = "rag" ]; then
  precisa+=("${RAG_MODELO:-nomic-embed-text}")
fi
for m in "${precisa[@]}"; do
  if ! grep -q "\"$m" <<<"$modelos"; then
    echo "modelo $m não está baixado: rode  ollama pull $m"
    exit 1
  fi
done

# ---------- 4. ponte de teste (só no modo teste) ----------
if [ "$modo" = "teste" ]; then
  porta="${PONTE_PORTA:-8993}"
  if curl -s -o /dev/null "http://localhost:$porta/api/v1/agent/status"; then
    echo "a porta $porta já está em uso (a sua API local?). Pare ela ou use PONTE_PORTA=outra"
    exit 1
  fi
  mkdir -p bin
  go build -o bin/ponte-teste ./cmd/ponte-teste
  ./bin/ponte-teste &
  ponte_pid=$!
  for _ in $(seq 1 20); do
    curl -sf "http://localhost:$porta/api/v1/agent/status" >/dev/null && break
    sleep 0.5
  done
  echo
  echo "  chat de teste: http://localhost:$porta"
  echo
fi

# ---------- 5. worker ----------
echo "worker: $modo · $( [ -f "$arquivo" ] && echo "$arquivo" || echo "sem $arquivo" ) · ${APP_API_URL:-ws://localhost:8993/api/v1/agent/worker}"

if [ "$arquivo" = ".env.producao" ] && command -v caffeinate >/dev/null; then
  # Em produção o Mac não pode dormir, senão o chat do site fica offline.
  # -i: sem repouso por inatividade; -w: só enquanto este script estiver vivo.
  caffeinate -i -w $$ &
fi

# Sem exec: o script continua vivo para, ao sair, parar o Ollama que ele subiu.
go run ./cmd/worker
