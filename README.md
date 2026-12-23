# CPEnviaXML (`acw-agentes`)

Aplicativo nativo Windows (64 bits, 100% Go puro) que roda minimizado na bandeja do sistema ao lado do PDV ACW para:

1. **Checagem diária de contingência:** verifica cupons NFC-e pendentes de transmissão no banco Firebird (somente leitura) e envia alerta por e-mail para a loja e o suporte.
2. **Envio mensal dos XMLs:** a partir do dia configurado, envia à contabilidade os XMLs das NFC-e do mês anterior (divididos em partes `.zip` dentro do limite de anexo), **somente se não houver contingência pendente**.
3. **Interface nativa na bandeja:** duplo clique no ícone exibe o status do último e-mail enviado e permite disparar reenvio manual (último período ou período específico), respeitando a trava de contingência.

## Estrutura do projeto

```text
.
├── cmd/
│   └── CPEnviaXML/              # ponto de entrada do binário CPEnviaXML.exe
├── internal/
│   ├── shared/
│   │   ├── config/              # carga e validação do config.yaml
│   │   ├── firebird/            # conexão Firebird 2.5 somente leitura e consultas.go
│   │   ├── logging/             # slog + rotação de arquivo
│   │   └── secret/              # DPAPI para cifrar/decifrar senhas
│   └── mailer/
│       ├── scheduler/           # decisão do que executar a cada ciclo
│       ├── contingencia/        # consulta de cupons pendentes
│       ├── xmls/                # coleta, classificação, divisão em partes e .zip
│       ├── email/               # envio SMTP e templates HTML
│       │   └── templates/
│       ├── state/               # persistência atômica em state.json
│       ├── job/                 # orquestração das rotinas diária, mensal e reenvio manual
│       └── ui/                  # bandeja do Windows e telas nativas Win32 em Go puro
├── configs/                     # exemplo de configuração (config.example.yaml)
├── scripts/                     # scripts de build
├── go.mod
└── README.md
```

## Comandos previstos

```powershell
# Modo padrão: abre minimizado na bandeja do Windows
CPEnviaXML.exe [--config caminho\config.yaml]

# Execução em console para depuração
CPEnviaXML.exe run [--uma-vez] [--config caminho\config.yaml]

# Cifrar senha SMTP com DPAPI e gravar no config.yaml
CPEnviaXML.exe set-senha [--config caminho\config.yaml] smtp
```

## Build e testes

```powershell
$env:CGO_ENABLED="0"; $env:GOOS="windows"; $env:GOARCH="amd64"
go build ./...
go vet ./...
go test ./...
```

Para gerar o executável `CPEnviaXML.exe`:

```powershell
$env:CGO_ENABLED="0"; $env:GOOS="windows"; $env:GOARCH="amd64"
go build -o CPEnviaXML.exe ./cmd/CPEnviaXML
```
