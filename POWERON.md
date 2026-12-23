# Cópia do AstraCalls usada pela Power On

Esta é a cópia (fork) do [AstraOnlineWeb/AstraCalls](https://github.com/AstraOnlineWeb/AstraCalls)
usada pela plataforma Power On (fm1.com.br) para as ligações de WhatsApp dentro da Central.

- **Base:** upstream `main` em b13ea93 (v1.1.8, 07/12/2026), sem alterações de código.
- **Imagem:** `ghcr.io/fabiomachado619/astracalls`, montada pelo workflow
  `.github/workflows/imagem-poweron.yml` (só amd64, runner gratuito do GitHub).
  Nunca montar imagem na VPS.
- **Onde roda:** VPS manager1 (Docker Swarm), no lugar do serviço `astracalls_wacalls`.
  Em produção, usar sempre a tag fixa `:sha-xxxxxxx`, nunca `:main`.
- **Correções nossas:** commit nesta cópia com mensagem clara; anotar aqui embaixo.
- **Puxar melhorias do original:** "Sync fork" no GitHub (ou merge do upstream),
  conferir o CHANGELOG, gerar imagem nova e trocar a tag na VPS com backup do Postgres.
- **Licença:** AGPL-3.0. Mudanças feitas aqui ficam públicas nesta cópia. A Power On só
  conversa com o AstraCalls pela API, então o código da Power On não é afetado.

## Alterações nossas

- `GET /api/sessions/{sid}/qr.png`: devolve o QR do pareamento em PNG (o Broker guarda o último
  QR de cada sessão). Usado pelo painel de chips da Power On, que não escuta o SSE.
  Arquivos: `cmd/server/poweron_qr.go`, `broker.go` (LastQR) e a rota em `httpapi.go`.
- `POST /messages/audio` com `ptt:true, convert:true`: converte qualquer áudio (webm/mp3/wav) em OGG/Opus
  com ondinhas e duração antes de enviar (reaproveita `transcodeVoice`). Arquivo: `messaging.go`.
- Envio de vídeo: o índice do MP4 (moov) vai para o começo antes do upload, sem recodificar. Sem isso, o
  `StreamingSidecar` (que chegou na v1.1.x) fazia o celular do cliente dar erro ao baixar o vídeo. Se não der para
  arrumar, o vídeo vai sem o sidecar. Arquivos: `poweron_video.go`, `messaging.go` e `chatwoot.go`.
