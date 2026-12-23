# Contexto do projeto: acw-mailer

Serviço Windows em Go que roda ao lado do PDV ACW. Ele faz duas coisas:

1. **Checagem diária de contingência:** avisa a loja e o suporte por e-mail quando existem NFC-e em contingência pendentes de transmissão.
2. **Envio mensal dos XMLs:** no dia 01, envia para a contabilidade os XMLs das NFC-e do mês anterior, mas **somente se não houver contingência pendente**.

O reenvio automático das contingências à SEFAZ está **fora do escopo** deste programa (ver "Evolução futura").

---

## 0. Modo de trabalho (OBRIGATÓRIO)

Estas regras valem para todo o desenvolvimento e têm prioridade sobre qualquer outra instrução deste arquivo.

### 0.1 Desenvolvimento gradual

- Implemente **uma etapa por vez**, seguindo o roteiro da seção 0.4. Não adiante código de etapas futuras.
- Cada etapa termina com código que **compila e tem os testes passando** (`go build ./...`, `go vet ./...` e `go test ./...`).
- Ao concluir uma etapa, **pare** e apresente um resumo com:
  - o que foi feito;
  - os arquivos criados ou alterados;
  - como testar;
  - as pendências encontradas.
- Só passe para a etapa seguinte quando o usuário pedir.

### 0.2 Plano de execução antes de codificar

**Antes de escrever ou alterar qualquer código**, gere um plano de execução da etapa e **aguarde a aprovação explícita do usuário**, por exemplo "aprovado" ou "pode seguir".

- Sem aprovação, não crie, edite nem apague arquivos de código.
- Se o usuário pedir ajustes, revise o plano e peça aprovação de novo.
- Se, durante a implementação, surgir a necessidade de sair do que foi aprovado (outro arquivo, outra dependência, outra abordagem), **pare**, explique o motivo e peça aprovação para a mudança.
- Correções pequenas pedidas diretamente pelo usuário (um bug pontual, um ajuste de texto) não precisam de plano completo. Basta descrever a alteração em uma ou duas linhas antes de aplicar.

### 0.3 Modelo do plano de execução

```markdown
## Plano — Etapa N: <nome>

**Objetivo:** <o que esta etapa entrega, em 1–2 frases>

**Fora do escopo desta etapa:** <o que fica para depois>

**Arquivos**
| Ação | Caminho | Conteúdo |
|---|---|---|
| criar | internal/... | ... |
| alterar | ... | ... |

**Dependências novas:** <pacote@versão e motivo, ou "nenhuma">

**Decisões técnicas:** <escolhas relevantes e alternativas descartadas>

**Testes:** <quais testes serão escritos e o que cobrem>

**Como validar:** <comandos para o usuário rodar e o resultado esperado>

**Riscos e dúvidas:** <pontos da seção 7 que afetam esta etapa, perguntas ao usuário>
```

### 0.4 Roteiro de etapas

| # | Etapa | Entrega |
|---|---|---|
| 1 | Esqueleto do projeto | `go.mod`, estrutura de pastas, `main.go` com subcomandos vazios e o README |
| 2 | Configuração | Carregar e validar o `config.yaml` e ler o `NUMPDV` do `AcwPdv.INI`, com testes |
| 3 | Log e estado | slog com rotação de arquivo e `state.json` com escrita atômica, com testes |
| 4 | Segredos | DPAPI e subcomando `set-senha` |
| 5 | Checagem de contingência | Conexão Firebird e `ContingenciaChecker`, com teste usando fake e teste manual contra o banco local |
| 6 | E-mail | `Mailer` SMTP e templates, com envio de teste via `run --uma-vez` |
| 7 | Rotina diária | Scheduler e job de checagem com alerta, com testes de data usando `Clock` |
| 8 | Coleta e divisão dos XMLs | Listagem, classificação, divisão em partes e geração dos .zip, com testes |
| 9 | Rotina mensal | Bloqueio por contingência, envio em partes e retomada, com testes |
| 10 | Serviço Windows | `install`, `uninstall`, `start`, `stop`, Event Log e `scripts/install.ps1` |
| 11 | Endurecimento | Revisão de erros e logs, README final e teste de ponta a ponta numa máquina com PDV |

A ordem pode ser alterada pelo usuário. Cada etapa precisa de um plano aprovado, conforme a seção 0.2.

---

## 1. Ambiente do PDV (máquina do cliente)

| Item | Valor |
|---|---|
| Pasta do PDV | `C:\acwpdv` |
| Banco local | `C:\AcwPdv\acwcaixa.gdb` (Firebird **2.5**, dialeto/charset a confirmar) |
| Servidor Firebird | Serviço `FirebirdServerDefaultInstance`, escutando em `localhost:3050` |
| Autenticação Firebird | `native` (usuário e senha; não há autenticação confiável do Windows) |
| Config do PDV | `C:\acwpdv\AcwPdv.INI` (seção `[PDV]` → `NUMPDV`; seção `[EMAIL]` com SMTP legado) |
| XMLs a enviar | `C:\acwpdv\Nfce\Cfe\AAAAMM\` (uma subpasta por **mês de emissão**) |
| Pasta `C:\acwpdv\ENVIADO` | **Não usar.** Ela só registra o que foi transmitido à SEFAZ. |
| Outras pastas em `Nfce\` | `Canceladas`, `Contingencia`, `Enviadas`, `Inutilizadas`, `Rejeitadas`, `Schemas`: **não fazem parte do envio** |

A pasta `Cfe\AAAAMM` contém **notas válidas e canceladas misturadas**. As duas devem ser enviadas.

---

## 2. Regras de negócio

### 2.1 Contingência

- A tabela é `CUPOM` e o campo é `STATUSSAT`. **`STATUSSAT = 'P'`** significa cupom em contingência pendente de envio.
- A consulta considera uma **janela de datas**, configurável, com padrão de **30 dias**.
- **Os nomes das colunas de data, número e valor do cupom ainda não foram levantados.** Não invente nomes: deixe-os como parâmetros de configuração ou constantes marcadas com `// TODO: confirmar coluna` até que sejam confirmados.

Consulta de referência:

```sql
SELECT <numero>, <data>, <valor>
FROM CUPOM
WHERE STATUSSAT = 'P'
  AND <data> >= ?          -- data inicial calculada pelo programa
ORDER BY <data>
```

O acesso ao banco é **somente leitura**. O programa nunca faz `INSERT`, `UPDATE` ou `DELETE`.

### 2.2 Rotina diária: checagem de contingência

- Roda todo dia, no horário `contingencia.horario_checagem`.
- Data inicial da consulta: `hoje - janela_dias`.
- **Se houver pendências:** envia o e-mail de alerta para `destinatarios.loja_suporte`.
- **Se não houver:** não faz nada, apenas registra no log.
- Roda no máximo uma vez por dia. A última data executada fica no `state.json`.

### 2.3 Rotina mensal: envio dos XMLs

- Roda a partir do dia `envio.dia_mes` (padrão 1), depois do horário `envio.horario`.
- O período enviado é o **mês anterior**. A pasta de origem é `Cfe\AAAAMM` desse mês.
- Antes de enviar, verifica a contingência com data inicial = **a mais antiga entre `hoje - janela_dias` e o dia 1º do mês anterior**. Isso garante que o mês inteiro seja coberto, inclusive meses de 31 dias.
  - **Se houver pendência:** não envia. Manda o alerta para `loja_suporte`, com no máximo um alerta a cada `alerta_contingencia.reenviar_a_cada`, e tenta de novo no próximo ciclo.
  - **Se não houver:** gera os .zip, envia para `destinatarios.contabilidade` e marca o período como enviado.
- **Recuperação:** se a máquina estiver desligada no dia 01, o envio acontece assim que o serviço voltar a rodar e o período anterior ainda não constar como enviado.
- **Idempotência:** um período marcado como enviado no `state.json` nunca é reenviado automaticamente.
- **Pasta vazia ou inexistente:** comportamento definido por `envio.sem_movimento`, que pode ser `avisar` (e-mail "sem movimento" para a contabilidade) ou `ignorar`.

### 2.4 Divisão em partes (limite de anexo)

O provedor limita cada e-mail a **20 MB** (`envio.limite_email_mb`). O XML do mês inteiro costuma passar disso, então o envio pode ser dividido em **vários e-mails**.

- **Orçamento por e-mail:** o anexo é codificado em base64 com quebras de linha MIME, o que aumenta o tamanho em cerca de 1,37 vez. O tamanho máximo do .zip por parte é:
  `orcamento = (limite_email_mb * 1024 * 1024 - margem_cabecalho) / 1.37`, com `margem_cabecalho` de cerca de 100 KB.
- **Cada parte é um .zip independente e completo**, e não um zip dividido em volumes. A contabilidade precisa conseguir abrir cada parte sozinha.
- **Empacotamento:**
  1. Liste os XMLs da pasta e ordene pelo nome, o que deixa a divisão determinística.
  2. Comprima cada arquivo individualmente com `compress/flate` para saber o tamanho comprimido exato.
  3. Distribua os arquivos em sequência: quando o próximo arquivo ultrapassaria o orçamento, feche a parte atual e abra a seguinte.
  4. Grave cada entrada com `zip.Writer.CreateRaw` (Go 1.17+), reaproveitando os dados já comprimidos.
  5. Se um único arquivo ultrapassar o orçamento sozinho, registre o erro e interrompa, o que não deve acontecer com XML de NFC-e.
- **Estrutura interna de cada .zip:** os arquivos vão para `autorizadas/` e `canceladas/`. **O critério para distinguir canceladas de válidas ainda está pendente:** pode ser o nome do arquivo ou o conteúdo do XML. Isole esse critério numa única função e marque com `// TODO: confirmar critério`.
- **Nome dos arquivos:** `NFCe_PDV<NUMPDV>_<AAAAMM>_parte<N>de<T>.zip`, ou `NFCe_PDV<NUMPDV>_<AAAAMM>.zip` quando houver uma parte só.
- **Assunto:** `<envio.assunto> - <MM/AAAA>`, mais o sufixo `envio.sufixo_parte` (padrão ` (parte {n} de {total})`) **somente quando houver mais de uma parte e o assunto deverá ser configurado no yaml**.
- **Corpo:** período, número do PDV, total de XMLs no envio, quantos vão nesta parte e "parte N de T".
- **Retomada:** os .zip são gerados em `dados\envios\<AAAAMM>\` e mantidos até que todas as partes sejam enviadas. O `state.json` registra quais partes já foram enviadas. Numa falha na parte 2, a nova tentativa começa pela parte 2, sem gerar os arquivos de novo e sem reenviar a parte 1. Quando todas forem enviadas, o período é marcado como concluído e a pasta é apagada.

### 2.5 E-mail de alerta de contingência

- **Destinatários:** `destinatarios.loja_suporte`.
- **Assunto:** `[ALERTA] Contingência pendente - PDV <NUMPDV> - <razão social>`.
- **Corpo:** informa que o caixa tem contingência pendente e precisa de atuação, com a quantidade de cupons pendentes e uma tabela com número, data e valor. Quando a mensagem vier do envio mensal, informa também que **os XMLs do mês não foram enviados** à contabilidade por causa da pendência.

---

## 3. Arquitetura

```
acw-agentes/
├── cmd/
│   └── acw-mailer/main.go       # subcomandos: install | uninstall | start | stop | run | set-senha
├── internal/
│   ├── shared/
│   │   ├── config/              # carrega e valida config.yaml
│   │   ├── firebird/            # abertura da conexão e DSN
│   │   ├── logging/             # slog + rotação de arquivo + Event Log
│   │   ├── secret/              # DPAPI: cifra e decifra senhas
│   │   └── winsvc/              # integração com o SCM do Windows
│   └── mailer/
│       ├── scheduler/           # decide o que rodar a cada ciclo (diária/mensal)
│       ├── contingencia/        # Checker: Pendentes(ctx, desde) ([]Cupom, error)
│       ├── xmls/                # coleta, classifica, divide em partes, gera zip
│       ├── email/               # SMTP + templates
│       │   └── templates/       # alerta_contingencia.html, envio_mensal.html, sem_movimento.html
│       ├── state/               # state.json com escrita atômica (arquivo temporário + rename)
│       └── job/                 # orquestra as rotinas
├── configs/config.example.yaml
├── scripts/install.ps1
├── go.mod
└── README.md
```

O repositório se chama `acw-agentes` porque no futuro deve receber um segundo serviço, o de reenvio de contingência, que vai reaproveitar `internal/shared`.

### Interfaces (permitem testar sem banco e sem SMTP)

```go
type ContingenciaChecker interface {
    Pendentes(ctx context.Context, desde time.Time) ([]Cupom, error)
}

type Coletor interface {
    GerarPartes(ctx context.Context, periodo Periodo, destino string) ([]Parte, error)
}

type Mailer interface {
    Enviar(ctx context.Context, msg Mensagem) error
}

type Clock interface { Now() time.Time } // relógio injetável para testar datas
```

### Ciclo do serviço

1. O serviço acorda a cada `intervalo_verificacao` (padrão 30 min).
2. Executa a rotina diária se a data de hoje ainda não foi checada e já passou do horário configurado.
3. Executa a rotina mensal se o mês anterior ainda não foi concluído e já passou do dia e do horário configurados.
4. Uma falha num ciclo, como banco fora do ar ou SMTP com erro, é registrada no log e repetida no ciclo seguinte. O serviço **nunca** encerra por causa de uma falha de rotina.
5. Atende `Stop` e `Shutdown` do SCM cancelando o `context`.

---

## 4. Configuração (`config.yaml`, ao lado do executável)

```yaml
pdv:
  pasta: C:\acwpdv
  ini: C:\acwpdv\AcwPdv.INI          # de onde vem o NUMPDV
  pasta_xml: C:\acwpdv\Nfce\Cfe

firebird:
  host: localhost
  porta: 3050
  banco: C:\AcwPdv\acwcaixa.gdb
  usuario: SYSDBA                    # de preferência um usuário só de leitura
  senha_cifrada: ""                  # gerada por: acw-mailer set-senha firebird
  colunas_cupom:                     # TODO: confirmar
    numero: ""
    data: ""
    valor: ""

smtp:
  host: smtp.exemplo.com.br
  porta: 587
  tls: starttls                      # starttls | ssl | nenhum
  usuario: envio@exemplo.com.br
  senha_cifrada: ""                  # gerada por: acw-mailer set-senha smtp
  remetente: "PDV <envio@exemplo.com.br>"

destinatarios:
  contabilidade: [contador@escritorio.com.br]
  loja_suporte:  [gerente@loja.com.br, suporte@empresa.com.br]

contingencia:
  horario_checagem: "07:00"
  janela_dias: 30

alerta_contingencia:
  reenviar_a_cada: 24h

envio:
  dia_mes: 1
  horario: "08:00"
  assunto: "XMLs NFC-e"
  sufixo_parte: " (parte {n} de {total})"
  limite_email_mb: 20
  sem_movimento: avisar              # avisar | ignorar

servico:
  intervalo_verificacao: 30m
  pasta_dados: .\dados               # state.json, envios\ e logs\
```

O carregamento valida tudo na inicialização e falha com uma mensagem clara caso falte algum campo obrigatório ou haja um valor inválido.

---

## 5. Dependências sugeridas

| Uso | Pacote |
|---|---|
| Serviço Windows | `golang.org/x/sys/windows/svc`, `svc/mgr`, `svc/eventlog` |
| Firebird 2.5 | `github.com/nakagami/firebirdsql`, que é Go puro e não precisa do `fbclient.dll`. Para Firebird abaixo da versão 3, use `wire_crypt=false` no DSN. Valide também o charset do banco, provavelmente WIN1252. |
| SMTP | `github.com/wneessen/go-mail` |
| YAML | `gopkg.in/yaml.v3` |
| Log | `log/slog` (stdlib) + `gopkg.in/natefinch/lumberjack.v2` para rotação |
| DPAPI | `CryptProtectData` via `golang.org/x/sys/windows`, com escopo de máquina, porque o serviço roda como LocalSystem |
| Zip | `archive/zip` + `compress/flate` (stdlib) |

---

## 6. Convenções

- **Plataforma:** compilar com `GOOS=windows GOARCH=amd64`. O driver Firebird é Go puro, então o binário de 64 bits funciona mesmo com o Firebird 2.5 de 32 bits.
- **Datas:** usar o fuso local da máquina (`America/Sao_Paulo`) e sempre obter a hora pela interface `Clock`.
- **Segredos:** nunca deixar senha em texto puro no YAML, no log ou no repositório. O subcomando `set-senha` lê a senha do terminal e grava o valor cifrado.
- **Banco:** somente leitura, com transações curtas e conexão aberta por rotina, não mantida aberta o tempo todo. O PDV usa o mesmo banco, então nada de lock longo.
- **Arquivos do PDV:** somente leitura. Nunca mover, renomear ou apagar nada em `C:\acwpdv`.
- **Logs:** em português, estruturados com slog, sem dados pessoais (CPF do consumidor etc.).
- **Testes:**
  - Testes de tabela para o cálculo de período e janela: virada de ano, meses de 28, 29, 30 e 31 dias, máquina desligada no dia 01.
  - Testes para a divisão em partes: limite exato, um único arquivo, pasta vazia.
  - Testes para a retomada de partes.
  - Fakes das interfaces da seção 3.
- **Modo console:** `acw-mailer run` executa o mesmo ciclo em primeiro plano, para depuração. Uma flag `--uma-vez` executa uma única rodada e sai.

---

## 7. Pendências conhecidas (não inventar, perguntar)

1. Nomes das colunas de data, número e valor na tabela `CUPOM`.
2. Valores possíveis de `STATUSSAT` além de `'P'`.
3. Como distinguir notas canceladas de válidas na pasta `Cfe\AAAAMM`: pelo nome do arquivo ou pelo conteúdo do XML.
4. Charset do banco `acwcaixa.gdb`.
5. Se o envio mensal legado do PDV (seção `[EMAIL]` do INI) será desligado quando este serviço entrar em produção, para evitar envio duplicado.

## 8. Evolução futura (fora do escopo agora)

Um **serviço separado**, `cmd/acw-contingencia`, no mesmo repositório, para reenviar as contingências à SEFAZ em paralelo ao PDV. Hoje o PDV reenvia de forma síncrona e o caixa fica travado. Pontos já discutidos:

- **Reserva atômica no banco:** `UPDATE ... SET STATUSSAT = '<em envio>' WHERE ... AND STATUSSAT = 'P'`, para que o PDV e o serviço não reenviem a mesma nota.
- **Consultar antes de reenviar:** consultar o protocolo pela chave antes de retransmitir.
- **Dono do reenvio:** definir se o PDV para de reenviar quando o serviço estiver ativo.
- **Permissões separadas:** esse serviço precisa de escrita no banco e de acesso ao certificado A1. O `acw-mailer` continua só com leitura.
