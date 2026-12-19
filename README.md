# LiteNVR

DVR virtual leve para câmeras IP (RTSP/ONVIF), feito em Go, com frontend React embutido e integração com o Home Assistant no estilo do Agent DVR.

- **Um binário só** (cerca de 8 MB) + FFmpeg. O vídeo é **copiado**, sem recodificar, então a CPU fica baixa.
- **Gravação desligada por padrão.** Liga com a flag `-record` ou por câmera, na tela ou no Home Assistant.
- **SQLite** guardando as câmeras (endereço, usuário, senha, pasta), os controles (ligada, gravação, detecção, alertas) e o alarme. Tudo sobrevive a reinícios.
- **Detecção de movimento** simples e barata (quadros 80×45 em cinza, 2 por segundo). Ignora mudanças bruscas de luz.
- **Modo "só movimento":** grava continuamente e apaga depois os trechos sem movimento, mantendo uma margem antes e depois de cada evento.
- **Home Assistant via MQTT discovery:** painel de alarme, câmera, switches, sensores e botão de foto.
- **Descoberta de câmeras:** WS-Discovery ONVIF, varredura da porta 554, consulta ONVIF dos fluxos e teste com miniatura.
- **Backup e restauração** em JSON (com ou sem senhas) e cópia do banco `.db`.
- **API REST** documentada em OpenAPI 3.0, com Swagger UI em `/docs`.
- **Helm chart** com Mosquitto e **GitHub Action** publicando a imagem no `ghcr.io`.

## Telas

| Caminho | O que faz |
|---|---|
| `#/` | Câmeras ao vivo, alarme e controles por câmera |
| `#/camera/<nome>` | Gravações, eventos e fotos do dia, com player |
| `#/descobrir` | Procurar câmeras na rede, testar fluxos e salvar |
| `#/gerenciar` | Lista, edição (endereço, usuário, senha, pasta) e remoção |
| `#/backup` | Backup, restauração e informações do sistema |
| `/docs` | Swagger UI da API |

## Rodando

### Kubernetes (Helm)

```bash
helm install nvr ./charts/litenvr -n cameras --create-namespace \
  --set image.repository=ghcr.io/SEU_USUARIO/litenvr \
  --set recordings.hostPath=/mnt/hd/cameras \
  --set nodeSelector."kubernetes\.io/hostname"=NOME_DO_NO
```

O chart instala:

- **LiteNVR**, com volume pequeno para o banco e volume grande para as gravações (PVC, PVC existente ou pasta do nó);
- **Mosquitto** com usuário e senha gerados (desligue com `mqtt.enabled=false` para usar um broker existente);
- Secret com as senhas (reaproveitadas a cada `helm upgrade`).

As instruções que aparecem após a instalação mostram como pegar as senhas e configurar o MQTT no Home Assistant.

Valores mais usados (veja `values.yaml`):

| Valor | Padrão | Para quê |
|---|---|---|
| `recording.enabled` | `false` | Câmeras novas já começam gravando |
| `recording.retentionDays` | `7` | Dias guardados |
| `recording.maxDiskGB` | `0` | Limite total; apaga os mais antigos |
| `recordings.hostPath` / `existingClaim` / `size` | PVC de 100 Gi | Onde ficam as gravações |
| `extraVolumes` / `extraVolumeMounts` | — | Outros discos, para câmeras com pasta própria |
| `hostNetwork` | `false` | Necessário só para a busca ONVIF por multicast |
| `ingress.enabled` / `host` | `nvr.aries.lan.net` | Acesso por nome |

### Docker

```bash
docker build -t litenvr .
docker run -d --name litenvr -p 8080:8080 \
  -v $PWD/config.json:/config/config.json:ro \
  -v litenvr-data:/data -v /mnt/hd/cameras:/recordings \
  -e NVR_PASSWORD=troque-esta-senha litenvr
```

### Direto na máquina

Requisitos: Go 1.22+, um compilador C (o driver SQLite usa CGO), Node 20+ e FFmpeg.

```bash
(cd frontend && npm ci && npm run build)   # gera web/dist, embutido no binário
cd backend
go mod tidy && go build -o litenvr .
./litenvr -config ../config.json              # -record para câmeras novas já gravarem
```

## Configuração

O arquivo `config.json` é opcional para as câmeras: dá para cadastrar tudo pela tela. Exemplo completo em `config.example.json`.

| Chave | Padrão | Descrição |
|---|---|---|
| `data_dir` | `/data` | Banco, fotos e eventos |
| `recordings_dir` | = `data_dir` | Gravações; também `-recordings` ou `LITENVR_RECORDINGS` |
| `db_path` | `data_dir/litenvr.db` | Banco SQLite |
| `retention_days` | `7` | Dias guardados |
| `max_disk_gb` | `0` (sem limite) | Limite total das gravações |
| `segment_seconds` | `300` | Tamanho de cada arquivo MP4 |
| `auth` | — | Login HTTP Basic; sem senha, o programa não inicia |
| `mqtt` | — | Broker para o Home Assistant |
| `cameras` | `[]` | Câmeras fixas (aparecem como "arquivo de config." e só mudam por aqui) |

Valores aceitam `${VARIAVEL}` para virem de variáveis de ambiente ou de Secrets.

**Pasta das gravações:** cada câmera grava em `recordings_dir/<nome>`, a menos que tenha `storage_path` próprio (caminho absoluto; pastas do sistema são recusadas). Trocar a pasta não move gravações antigas.

**Senhas:** ficam no banco, separadas da URL, com o arquivo em permissão `600`. A API e a tela nunca devolvem a senha. O backup só a inclui se você marcar a opção.

## Home Assistant

1. Configure a integração **MQTT** apontando para o Mosquitto (o Helm mostra o endereço e como pegar a senha).
2. Os dispositivos aparecem sozinhos:

| Entidade | Tipo | Equivalente no Agent DVR |
|---|---|---|
| Alarme | `alarm_control_panel` (armar fora/em casa, desarmar; `triggered` com movimento) | Painel de alarme |
| Câmera | `camera` (imagem a cada 60 s, ou 5 s com movimento) | Câmera |
| Ligada | `switch` | Ligar/desligar câmera |
| Gravação | `switch` | `start_recording` / `stop_recording` |
| Detecção de movimento | `switch` | Ligar/desligar detecção |
| Alertas | `switch` | `enable_alerts` / `disable_alerts` |
| Tirar foto | `button` | `snapshot` |
| Movimento, Gravando, Conectada | `binary_sensor` | — |

Para vídeo ao vivo no painel, use a integração **MJPEG IP Camera**:

- MJPEG URL: `http://litenvr.cameras.svc.cluster.local:8080/api/cameras/sala/live.mjpg`
- Still image URL: `.../api/cameras/sala/snapshot.jpg`
- Usuário e senha do LiteNVR.

Exemplo de automação (avisar no celular quando o alarme disparar):

```yaml
automation:
  - alias: Alarme disparado
    trigger:
      - platform: state
        entity_id: alarm_control_panel.litenvr_alarme
        to: triggered
    action:
      - service: notify.mobile_app_seu_celular
        data:
          message: Movimento com o alarme armado!
          data:
            image: /api/camera_proxy/camera.sala
```

Os nomes exatos das entidades aparecem em Configurações > Dispositivos.

## API

- Swagger UI: `http://<servidor>:8080/docs` (carrega o Swagger UI pela internet, do jsDelivr)
- Especificação: `openapi.yaml` (também em `/openapi.yaml`)
- Comandos (POST/PUT) exigem `Content-Type: application/json`, o que bloqueia ataques vindos de outros sites pelo navegador.

```bash
curl -u admin:SENHA -H 'Content-Type: application/json' -X POST -d '{"on":true}' \
  http://localhost:8080/api/cameras/sala/record
curl -u admin:SENHA 'http://localhost:8080/api/backup?secrets=1' -o backup.json
```

## Publicar no GitHub (ghcr.io)

O workflow `.github/workflows/release.yml`:

- em PRs e na `main`: compila o frontend, roda `go vet`, `go test` e o build;
- na `main`: publica `ghcr.io/<dono>/litenvr:main`;
- numa tag `v*.*.*`: publica a imagem para amd64 e arm64 (`:0.2.0`, `:0.2`, `:latest`), o chart em `oci://ghcr.io/<dono>/charts/litenvr` e cria uma Release com o `.tgz`.

```bash
git tag v0.2.0 && git push origin v0.2.0
helm install nvr oci://ghcr.io/SEU_USUARIO/charts/litenvr --version 0.2.0 -n cameras --create-namespace
```

Pacotes novos no `ghcr.io` nascem privados. Para o cluster baixar sem credenciais, deixe-os públicos em GitHub > Packages > litenvr > Package settings, ou crie um `imagePullSecret`.

Rode `go mod tidy` uma vez e faça commit do `go.sum`, para builds reproduzíveis.

## Deploy automático no cluster (GitHub Actions + Tailscale)

O workflow `.github/workflows/deploy.yml` roda sozinho depois de cada release de tag (ou à mão, em Actions > deploy). O runner do GitHub entra na sua tailnet, alcança a API do Kubernetes pela rota do subnet router (o cluster fica atrás do CGNAT) e roda `helm upgrade --install --atomic`. Se o pod não ficar pronto em 5 minutos, volta sozinho para a versão anterior. No fim, confere o `/healthz`.

Configuração, uma vez só:

1. **Conta restrita no cluster** (só o namespace `cameras`, sem acesso ao resto):
   ```bash
   export KUBECONFIG=~/.kube/config-aries
   kubectl apply -f deploy/rbac.yaml
   SERVER=https://IP-DA-API-NA-LAN:6443 ./deploy/make-kubeconfig.sh > kubeconfig-github.yaml
   base64 -w0 kubeconfig-github.yaml    # vai para o segredo KUBECONFIG_B64
   ```
   Use o **IP da LAN** da API (a rota que o subnet router anuncia), não um nome que só resolve em casa. Depois apague `kubeconfig-github.yaml`.

2. **Tailscale**:
   - Na política de acesso, crie a tag e libere só a porta da API:
     ```json
     "tagOwners": { "tag:ci": ["autogroup:admin"] },
     "grants": [ { "src": ["tag:ci"], "dst": ["IP-DA-API-NA-LAN"], "ip": ["tcp:6443"] } ]
     ```
   - Em Settings > OAuth clients, crie um cliente com permissão de escrita em **Auth Keys** e a tag `tag:ci`.
   - Confirme que a rota `192.168.88.0/24` do subnet router está aprovada.

3. **GitHub** > Settings > Environments > novo ambiente `aries`, com os segredos:

   | Segredo | Conteúdo |
   |---|---|
   | `TS_OAUTH_CLIENT_ID` / `TS_OAUTH_SECRET` | Cliente OAuth do Tailscale |
   | `KUBECONFIG_B64` | Saída do passo 1 |
   | `GHCR_PULL_TOKEN` (opcional) | Token com `read:packages`, se a imagem for privada |

   No mesmo ambiente, "Required reviewers" faz cada deploy esperar a sua aprovação.

4. Ajuste `deploy/values-aries.yaml` (pasta das gravações no nó, `nodeSelector`, ingress). Ele não tem senhas.

O runner entra na tailnet como nó efêmero e sai ao terminar. A conta `github-deployer` só mexe no namespace `cameras`.

## Desenvolvimento

```bash
cd backend
./litenvr -config ../config.json             # backend em :8080
cd ../frontend && npm run dev                # Vite em :5173, com /api apontando para :8080

cd ../backend
go test ./...                             # testes (credenciais, banco, detector, validações)
```

## Limitações conhecidas

- O ao vivo é MJPEG (simples e compatível, mas usa mais banda que H.264/WebRTC).
- A detecção de movimento é por diferença de imagem, sem IA. Ajuste a sensibilidade por câmera em Gerenciar > Ajustes avançados.
- O trecho em gravação no momento de uma queda brusca (falta de energia, OOM kill) se perde. Num encerramento normal (SIGTERM, inclusive no Kubernetes), o MP4 é fechado corretamente.
- A busca ONVIF por multicast não atravessa a rede de pods do Kubernetes sem `hostNetwork`. A varredura da porta 554 e o IP manual funcionam.
- No Windows, compilar exige um compilador C (MinGW) por causa do SQLite.

## Estrutura

```
backend/main.go          configuração, flags, inicialização
backend/camera.go        gravação (FFmpeg segment), análise, movimento, ao vivo
backend/registry.go      câmeras em execução, sincronizadas com o banco
backend/store.go         SQLite (câmeras, controles, configurações)
backend/storage.go       retenção, modo "só movimento", limite de disco
backend/alarm.go         painel de alarme
backend/mqtt.go          cliente MQTT mínimo + Home Assistant discovery
backend/discovery.go     WS-Discovery, varredura, ONVIF, teste de URL
backend/web.go           API REST, backup, frontend embutido
backend/openapi.yaml  especificação OpenAPI 3.0
frontend/        React + Vite + TypeScript
charts/litenvr/  Helm chart (LiteNVR + Mosquitto)
deploy/          conta restrita (RBAC), gerador de kubeconfig e valores do cluster
.github/         release (imagem + chart) e deploy no cluster
```
