# Backend em MVC — design

**Status:** aguardando aprovação. **Ordem:** vem antes dos requisitos de gravação (formatos, modos, agenda).

## Por quê
O backend é um único pacote `main` com ~5 mil linhas. `web.go` mistura rotas, middleware de autenticação,
handlers e formatação de resposta. Os próximos requisitos (formatos de gravação, gravar por detecção/alerta/
demanda/agenda) vão tocar a câmera, o armazenamento e a API ao mesmo tempo; precisam de lugares claros para
entrar. O dono pediu: **um controller por prefixo de rota** (`/api/cameras` → `CameraController`,
`/api/backup` → `BackupController`, `/api/restore` → `RestoreController`, e assim por diante).

## Metas / fora de escopo
- Mesma API, mesmas respostas, mesmo comportamento. Binário único, mesmo `Dockerfile`/chart/CI (ajustes mínimos).
- Todos os testes atuais continuam verdes (movidos junto com o código que testam).
- **Fora de escopo:** qualquer funcionalidade nova; mudar rotas, JSON ou o esquema do SQLite.

## Abordagens consideradas
1. **Só renomear arquivos no pacote `main`** (`controller_camera.go`…). Barato e sem risco, mas é MVC só de nome:
   nada impede um controller de mexer no banco. Descartada.
2. **Subpacotes por papel (recomendada).** `models`, `services`, `controllers`, `views`, `router`; o `main` só liga as peças.
   Fronteiras reais, ao custo de exportar nomes e mover testes.
3. **Um pacote por recurso** (`camera/`, `alarm/`…, cada um com seu M, V e C). Bom para times grandes; para ~5 mil
   linhas gera pacotes minúsculos e ciclos de importação entre câmera, alarme e MQTT. Descartada.

## Estrutura (abordagem 2)
```
backend/
  main.go                  lê config, cria as peças e sobe o servidor (sem lógica)
  web/                     embed do frontend e docs (continua aqui por causa do go:embed)
  internal/
    config/                Config, loadConfig, flags
    models/                CameraRecord, Segment, Event, TokenRecord, Store (SQLite)
    services/              Camera (FFmpeg/gravação/movimento), Registry, Alarm, MQTT, Discovery,
                           Storage (retenção), Auth (sessões, tokens, Google)
    controllers/           um por recurso, ver abaixo
    views/                 JSON de resposta (CameraView, Info…), erros, entrega do SPA/docs/OpenAPI
    router/                rotas + middleware (autenticação, Content-Type JSON)
```
Regra de dependência: `controllers → services → models`; `views` só formata; `models` não importa ninguém.
Controllers não falam com o banco nem com o FFmpeg diretamente.

## Controllers (um por prefixo de rota)
Regra decidida pelo dono: **o controller é definido pelo primeiro segmento da rota** (depois de `/api`). Tudo que começa
com `/api/cameras` fica no `CameraController`, `/api/backup` no `BackupController`, `/api/restore` no `RestoreController`.
Não há controllers extras para subtemas (gravações, ao vivo): são ações do `CameraController`.

| Prefixo | Controller | Ações (método = verbo) |
|---|---|---|
| `/api/cameras` | `CameraController` | `List`, `Create`, `Config`, `Update`, `Delete`, `SetFlag`, `Live`, `Snapshot`, `SaveSnapshot`, `Recordings`, `Events`, `Snapshots` |
| `/media` | `MediaController` | `Serve` (`/media/:name/:file`, `/media/:name/snapshots/:file`) |
| `/api/alarm` | `AlarmController` | `Set` |
| `/api/backup`, `/api/backup.db` | `BackupController` | `Export`, `ExportDB` |
| `/api/restore` | `RestoreController` | `Restore` |
| `/api/discovery` | `DiscoveryController` | `Defaults`, `Scan`, `Streams`, `Test` |
| `/api/status` | `StatusController` | `Show` |
| `/api/info` | `InfoController` | `Show` |
| `/healthz` | `HealthController` | `Check` |
| `/api/tokens` | `TokenController` | `List`, `Create`, `Delete` |
| `/auth`, `/login/oauth2`, `/api/auth` | `AuthController` | `Methods`, `Me`, `AdminLogin`, `Logout`, `GoogleLogin`, `GoogleCallback` |

Os nomes das ações são verbos (`List`, `Create`, `Update`, `Delete`...), um método por rota; os arquivos seguem
`controllers/camera.go`, `controllers/backup.go` etc. O `CameraController` fica grande por regra; se necessário
divide-se em vários arquivos do mesmo controller (`camera_stream.go`, `camera_recordings.go`), sem criar outro tipo.

## Como migrar sem quebrar
Em etapas, cada uma compila e passa `go test ./...` antes da seguinte; commits pequenos numa só branch/PR:
1. `models` (registros + `Store`), 2. `config`, 3. `services` (câmera, registro, alarme, MQTT, descoberta, retenção, autenticação),
4. `views` (formatação), 5. `controllers` + `router`, 6. `main.go` fino; ajustar `Dockerfile` (`COPY backend/ ./`) e o caminho de teste do CI.
Verificação final: suíte completa, `go vet`, `gofmt`, comparar `openapi.yaml` com as rotas registradas, o binário sobe e o fluxo curl
(login admin, token, Bearer, revogar) responde igual ao de antes.

## Riscos
- Ao exportar nomes e mover testes, é fácil trocar sem querer o escopo de um nome; a suíte de auth/tokens/rotas existente é a rede de segurança.
- `go:embed` precisa ficar num pacote acima de `web/`; por isso o embed continua em `backend/`.
- O PR será grande (muitos arquivos movidos). Os commits por etapa permitem revisar uma por vez.

## Decisões minhas (podem ser trocadas)
- Nomes de pacote em inglês; mensagens ao usuário continuam em português como hoje.
- `internal/` para impedir uso externo; nomes dos controllers acima, um por prefixo de rota; o `CameraController` concentra tudo sob `/api/cameras`, como pedido.
