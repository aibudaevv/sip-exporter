# Справочник метрик

Все метрики экспортируются на эндпоинте `/metrics` в формате exposition Prometheus.

## Содержание

- [Лейблы](#лейблы)
  - [Лейбл carrier](#лейбл-carrier)
  - [Лейбл типа User-Agent](#лейбл-типа-user-agent)
  - [Лейблы геообогащения](#лейблы-геообогащения)
- [Системные метрики](#системные-метрики) — `packets_total`, `system_error_total`
- [Активные сессии](#активные-сессии) — `sessions`
- [Метрики SIP-запросов](#метрики-sip-запросов) — `invite_total`, `reinvite_total`, `register_total`, `bye_total` и др.
- [Метрики SIP-ответов (по кодам статуса)](#метрики-sip-ответов-по-кодам-статуса) — `100_total`…`606_total`
- [Здоровье регистраций](#здоровье-регистраций) — `register_success_total`, `register_failure_total`, `register_success_ratio`, `active_registrations`
- [Детекция фрода](#детекция-фрода) — `register_scan_total`, `invite_burst_total`, `register_country_change_total`, `fas_calls_total`
- [Мониторинг ёмкости](#мониторинг-ёмкости) — `sessions_limit`, `sessions_utilization`
- [Минуты трафика по направлению](#минуты-трафика-по-направлению) — `billable_seconds_total`
- [Метрики RTP-медиа](#метрики-rtp-медиа) — `rtp_packets_total`, `rtp_mos_score`, `rtp_jitter_milliseconds`, `rtp_pdv_milliseconds` и др.
- [Метрики RTCP (endpoint-reported)](#метрики-rtcp-endpoint-reported) — `rtcp_jitter_milliseconds`, `rtcp_rtt_milliseconds`, `rtcp_loss_fraction_percent`, `rtcp_cumulative_loss_total`, `rtcp_reports_total`
- [Метрики самомониторинга](#метрики-самомониторинга) — `socket_packets_*`, `rtp_dropped_total`, `channel_*`, `parse_errors_total`, `active_trackers`, `active_dialogs`, `build_info`
- [Метрики производительности RFC 6076](#метрики-производительности-rfc-6076)
  - [SER](#session-establishment-ratio-ser) — Session Establishment Ratio
  - [SEER](#session-establishment-effectiveness-ratio-seer) — Session Establishment Effectiveness Ratio
  - [ISA](#ineffective-session-attempts-isa) — Ineffective Session Attempts
  - [SCR](#session-completion-ratio-scr) — Session Completion Ratio
  - [ASR](#answer-seizure-ratio-asr) — Answer Seizure Ratio
  - [NER](#network-effectiveness-ratio-ner) — Network Effectiveness Ratio
  - [SDC](#session-duration-counter-sdc) — Session Duration Counter
  - [ISS](#ineffective-session-severity-iss) — Ineffective Session Severity
  - [RRD](#registration-request-delay-rrd) — Registration Request Delay
  - [SPD](#session-process-duration-spd) — Session Process Duration
  - [TTR](#time-to-first-response-ttr) — Time to First Response
  - [PDD](#post-dial-delay-pdd) — Post Dial Delay
  - [PBD](#post-bye-delay-pbd) — Post Bye Delay
  - [ORD](#options-response-delay-ord) — OPTIONS Response Delay
  - [LRD](#location-registration-delay-lrd) — Location Registration Delay
- [Метрики качества голоса (RFC 6035)](#метрики-качества-голоса-rfc-6035) — NLR, JDR, BLD, GLD, RTD, ESD, IAJ, MAJ, MOSLQ, MOSCQ, RLQ, RCQ, RERL
- [Алерты](#алерты) — преднастроенные правила и рекомендации по порогам

## Лейблы

SIP-метрики используют многоуровневую модель лейблов. Большинство SIP-метрик включают **четыре базовых лейбла**; raw-счётчики INVITE добавляют ещё **четыре**:

| Лейбл | Область | Значение | Описание |
|-------|---------|----------|----------|
| `carrier` | Базовый SIP-tier | Имя оператора из конфига | Source IP → CIDR-маппинг, разрешается при запросе |
| `ua_type` | Базовый SIP-tier | Тип UA из конфига | `User-Agent` → regex-маппинг, разрешается при запросе |
| `source_country` | Базовый SIP-tier | ISO 3166-1 alpha-2 | Страна вызывающего устройства. См. [Лейблы геообогащения](#лейблы-геообогащения) |
| `direction` | Базовый SIP-tier | `inbound` или `outbound` | Направление трафика с точки зрения сервера. См. [Лейбл direction](#лейбл-direction) |
| `destination_country` | Raw-метрики INVITE и `billable_seconds_total` | ISO alpha-2 или `"unknown"` | Страна назначения по префиксу номера E.164. См. [Лейблы геообогащения](#лейблы-геообогащения) |
| `caller_host` | Только INVITE (**opt-in**) | IP или домен | Хост-часть SIP URI из заголовка `From` |
| `called_host` | Только INVITE (**opt-in**) | IP или домен | Хост-часть SIP URI из заголовка `To` |
| `iface` | INVITE raw и socket-самомониторинг | Имя интерфейса | Настроенный capture-интерфейс, например `ens3` |

> **Примечание:** Сигнатуры отдельных метрик ниже показывают `{carrier="...",ua_type="..."}` для краткости. Используйте эту таблицу, чтобы определить полный набор лейблов для любой метрики:
>
> | Уровень | Метрики | Полный набор лейблов |
> |---------|---------|----------------------|
> | **Системные / самомониторинг без лейблов** | `packets_total`, `system_error_total`, `rtp_dropped_total`, `rtp_kernel_timestamp_missing_total`, `rtcp_orphan_reports_total`, `channel_length`, `channel_capacity`, `active_dialogs` | *(нет)* |
> | **Socket-самомониторинг** | `socket_packets_received_total`, `socket_packets_dropped_total` | `iface` |
> | **Типизированный самомониторинг** | `parse_errors_total`, `active_trackers` | `type` |
> | **Build-самомониторинг** | `build_info` | `version` |
> | **Базовый SIP** | SIP-запросы и status-ответы, SER/SEER/ISA/SCR/ASR/NER, SDC/ISS, RRD/SPD/TTR/PDD/ORD/LRD/PBD, VQ-отчёты, sessions, здоровье регистраций (`register_success_total`, `register_success_ratio`, `active_registrations`) | `carrier, ua_type, source_country, direction` |
> | **Ошибки рег.** | `register_failure_total` | `carrier, ua_type, source_country, direction, code` |
> | **Ретрансляции** | `sip_retransmission_total` | `carrier, ua_type, source_country, direction, method` |
> | **RTP** | `rtp_duplicate_packets_total`, `rtp_out_of_order_total`, `rtp_pdv_milliseconds`, `rtp_mos_f1`, `rtp_mos_f2`, `rtp_mos_adaptive`, `rtp_r_factor`, `rtp_burst_loss_density`, `rtp_gap_loss_density`, `rtp_active_streams` | `carrier, ua_type, codec, source_country, direction` |
> | **RTP media leg** | `rtp_packets_total`, `rtp_packets_lost_total`, `rtp_jitter_milliseconds`, `rtp_mos_score` | `carrier, ua_type, codec, source_country, direction, media_leg` |
> | **RTP presence** | `rtp_leg_outcomes_total` | `carrier, ua_type, source_country, direction, media_leg, result` |
> | **RTP dialog** | `rtp_oneway_calls_total`, `sessions_missing_rtp_total` | `carrier, ua_type, source_country, direction` |
> | **Обучение RTP alias** | `rtp_endpoint_mismatch_total` | `carrier, direction, type` |
> | **Активные RTP alias** | `rtp_alias_active` | `carrier, direction` |
> | **Качество RTCP** | `rtcp_jitter_milliseconds`, `rtcp_loss_fraction_percent`, `rtcp_cumulative_loss_total`, `rtcp_rtt_milliseconds` | `carrier, ua_type, codec, source_country, direction` |
> | **RTCP-отчёты** | `rtcp_reports_total` | `carrier, ua_type, source_country, direction, type` |
> | **INVITE raw** | `invite_total`, `invite_200_total` | `carrier, ua_type, source_country, direction, destination_country, caller_host, called_host, iface` |
> | **INVITE redirects** | `invite_3xx_total` | `carrier, ua_type, source_country, direction` |
> | **Фрод** | `register_country_change_total`, `register_scan_total`, `invite_burst_total` | `carrier, source_country, direction` |
> | **Фрод (call-level)** | `fas_calls_total` | `carrier, ua_type, source_country, direction` |
> | **Короткие вызовы** | `short_calls_total` | `carrier, ua_type, source_country, direction, threshold` |
> | **Трафик** | `billable_seconds_total` | `carrier, destination_country, direction` |
> | **Ёмкость** | `sessions_limit`, `sessions_utilization` | `carrier` |

`carrier` и `ua_type` по умолчанию `"other"`, если не настроены или нет совпадения. `source_country` по умолчанию `"unknown"`, если ни `carrier.country`, ни GeoIP-БД недоступны.

**Пример:**
```
sip_exporter_invite_total{carrier="carrier-a",ua_type="yealink",source_country="RU",direction="inbound",destination_country="US",caller_host="10.1.5.20",called_host="sip.example.com",iface="ens3"} 1523
sip_exporter_200_total{carrier="carrier-a",ua_type="yealink",source_country="RU",direction="inbound"} 847
sip_exporter_ser{carrier="carrier-a",ua_type="yealink",source_country="RU",direction="inbound"} 95.2
```

### Метрики БЕЗ лейблов `carrier` и `ua_type`

Следующие метрики являются системными и не включают ни один из этих лейблов:

- `sip_exporter_system_error_total` — внутренние ошибки экспортёра (не SIP-трафик)
- `sip_exporter_packets_total` — разобранные SIP-пакеты, кроме распознанных повторных INVITE

### Поведение по умолчанию

- Если конфиг операторов не предоставлен (`SIP_EXPORTER_CARRIERS_CONFIG` не задан), метрики с `carrier` используют `carrier="other"`.
- Если конфиг user-agents не предоставлен (`SIP_EXPORTER_USER_AGENTS_CONFIG` не задан), метрики с `ua_type` используют `ua_type="other"`.

### Лейбл carrier

Лейбл `carrier` сопоставляет IP-адрес источника пакета с оператором из конфигурации. Коррелированные ответы INVITE/REGISTER наследуют оператора запроса; метрики жизненного цикла диалога и RTP используют контекст исходного INVITE. Остальные raw-счётчики используют источник самого пакета. Подробности — в алгоритме определения ниже.

### Конфигурация

| Переменная | По умолчанию | Обязательна | Описание |
|------------|--------------|-------------|----------|
| `SIP_EXPORTER_CARRIERS_CONFIG` | — | нет | Путь к YAML-файлу с CIDR-маппингом операторов |
| `SIP_EXPORTER_USER_AGENTS_CONFIG` | — | нет | Путь к YAML-файлу с маппингом User-Agent → тип |

**Формат конфигурационного файла:**
```yaml
carriers:
  - name: "mobile-operator-a"
    cidrs:
      - "10.1.0.0/16"
      - "10.2.0.0/16"

  - name: "sip-trunk-provider"
    cidrs:
      - "192.168.10.0/24"
      - "192.168.11.0/24"

  - name: "enterprise-pbx"
    cidrs:
      - "172.16.5.0/24"
```

См. [`examples/carriers.yaml`](../examples/carriers.yaml) — полный пример.

#### Как заполнять конфигурацию

- `name` — произвольная строка, используемая как значение лейбла `carrier` в Prometheus. Избегайте пробелов и спецсимволов.
- `cidrs` — список IPv4-подсетей в CIDR-нотации. Указывайте подсети **устройств, отправляющих SIP-запросы** (телефоны, SBC, АТС, SIP-прокси).
- **Порядок важен**: первое совпавшее CIDR-правило выигрывает (first match wins).
- IP-адреса, не попавшие ни в одно CIDR → `carrier="other"`.
- Если `SIP_EXPORTER_CARRIERS_CONFIG` не задан → все метрики используют `carrier="other"`.

**Рекомендации:**
- Группируйте CIDR по **логическому владельцу** (оператор, клиент, VLAN).
- Для мониторинга качества по клиентам: каждый клиент = отдельный carrier со своими подсетями.
- Для мониторинга по upstream-провайдерам: каждый провайдер = отдельный carrier.
- Избегайте пересекающихся CIDR между операторами — порядок может вызвать неожиданные результаты.

### Алгоритм разрешения

Carrier связанных ответов INVITE/REGISTER наследуется от запроса. У остальных счётчиков ответов он определяется по IP пакета; метрики задержек и завершения диалога используют сохранённый контекст:

```
1. Поступает SIP-запрос (INVITE/REGISTER/OPTIONS):
   - Source IP извлекается из IPv4-заголовка
   - IP сопоставляется с настроенными CIDR (first match wins)
   - Если нет совпадения — проверяется destination IP как fallback
   - Если нет совпадения → carrier="other"
   - Оператор сохраняется в трекере по Call-ID

2. Поступает SIP-ответ:
   - Для INVITE/REGISTER carrier извлекается из трекера по Call-ID
   - Ответы на INVITE → carrier из inviteTracker
   - Ответы на REGISTER → carrier из registerTracker
   - OPTIONS: carrier из optionsTracker только для ORD; счётчики ответов — по IP пакета
   - Если запись в трекере истекла (TTL 60с) → fallback на IP пакета ответа

3. Жизненный цикл диалога:
   - Диалог создаётся с carrier из INVITE-трекера
   - BYE 200 OK → carrier из записи диалога
   - Истечение Session-Expires → carrier из записи диалога
```

### Семантика carrier по метрикам

| Метрика | Источник carrier | Значение |
|---------|-----------------|----------|
| `invite_total{carrier}` | IP отправителя INVITE | Сколько вызовов инициировал этот оператор |
| `200_total{carrier}` | INVITE/REGISTER: трекер; иначе IP пакета | Сколько 200 OK для транзакций этого оператора |
| `sessions{carrier}` | Трекер INVITE → диалог | Активные диалоги, инициированные этим оператором |
| SER, SEER, ISA, SCR, ASR, NER | Трекер INVITE | Качество вызовов, инициированных этим оператором |
| RRD | Трекер REGISTER | Задержка регистрации для этого оператора |
| TTR | Трекер INVITE | Время до первого ответа для INVITE этого оператора |
| PDD | Трекер INVITE | Post Dial Delay (INVITE → 180 Ringing) для INVITE этого оператора |
| SPD | Диалог (carrier из INVITE) | Длительность сессий, инициированных этим оператором |
| ORD | Трекер OPTIONS | Задержка ответа OPTIONS для этого оператора |
| LRD | Трекер REGISTER | Задержка редиректа регистрации для этого оператора |
| `system_error_total` | Без carrier | Системные ошибки |
| `packets_total` | Без carrier | Учтённые SIP-пакеты, кроме распознанных повторных INVITE |

### Пример сценария

```
Конфигурация:
   carrier-A: 10.0.1.0/24  (мобильный оператор, отправляет INVITE)
   carrier-B: 10.0.2.0/24  (SIP-платформа, отвечает 200 OK)

Сценарий: абонент carrier-A звонит через платформу carrier-B

Пакет                   | Source IP  | Carrier           | Источник
INVITE                  | 10.0.1.5   | carrier-A         | IP → трекер
100 Trying              | 10.0.2.5   | carrier-A         | inviteTracker
200 OK                  | 10.0.2.5   | carrier-A         | inviteTracker
ACK                     | 10.0.1.5   | carrier-A         | IP (запрос)
BYE                     | 10.0.1.5   | carrier-A         | IP (запрос)
200 OK to BYE           | 10.0.2.5   | carrier-B         | IP ответа (счётчик); завершение — carrier-A

Результат:
  invite_total{carrier="carrier-A",ua_type="yealink"} += 1
  invite_200_total{carrier="carrier-A",ua_type="yealink"} += 1
  sessions{carrier="carrier-A",ua_type="yealink"} = N
  sdc_total{carrier="carrier-A",ua_type="yealink"} += 1
  SER{carrier="carrier-A",ua_type="yealink"} корректен

Метрики carrier-B: только счётчики ответов для нетрекаемых пакетов (если есть)
```

**Аналитический смысл:** `carrier` представляет **инициатора вызова**. Это соответствует:
- Биллинговой модели (платит звонящий)
- Метрикам RFC 6076 (все привязаны к инициатору INVITE)
- Планированию ёмкости («сколько сессий генерирует этот оператор?»

---

## Лейбл типа User-Agent

Лейбл `ua_type` классифицирует заголовок `User-Agent` по regex-шаблонам из YAML-конфига. Коррелированные ответы INVITE/REGISTER наследуют тип устройства запроса; метрики жизненного цикла диалога и RTP используют контекст исходного INVITE. Остальные raw-счётчики классифицируют заголовок самого пакета, используя `other`, если заголовка или совпадения нет.

**Почему это важно:**
- Разные SIP-устройства имеют разные паттерны сбоев — IP-телефоны ломаются не так, как софтфоны или SBC
- Траблшутинг: «Телефоны Yealink получают 408 timeout, а Grandstream — нет» — невозможно увидеть без `ua_type`
- Планирование ёмкости: «сколько вызовов от мобильных клиентов vs. настольных телефонов?»

### Поведение по умолчанию

Если конфиг user-agents не предоставлен (`SIP_EXPORTER_USER_AGENTS_CONFIG` не задан), метрики с `ua_type` используют `ua_type="other"`.

### Конфигурация

| Переменная | По умолчанию | Обязательна | Описание |
|------------|--------------|-------------|----------|
| `SIP_EXPORTER_USER_AGENTS_CONFIG` | — | нет | Путь к YAML-файлу с regex-шаблонами User-Agent |

**Формат конфигурационного файла:**
```yaml
user_agents:
  - regex: '(?i)^Yealink'
    label: yealink

  - regex: '(?i)^Grandstream'
    label: grandstream

  - regex: '(?i)^Cisco/SPA'
    label: cisco_spa

  - regex: '(?i)^Kamailio'
    label: kamailio

  - regex: '(?i)^Asterisk'
    label: asterisk

  - regex: '(?i)^FreeSWITCH'
    label: freeswitch
```

См. [`examples/user_agents.yaml`](../examples/user_agents.yaml) — полный пример с 11 шаблонами.

#### Как заполнять конфигурацию

- `regex` — регулярное выражение (Go-совместимое), применяемое к полному значению заголовка `User-Agent`. Используйте префикс `(?i)` для регистронезависимого сопоставления или привязку `^Yealink` для совпадения с начала.
- `label` — произвольная строка, используемая как значение лейбла `ua_type` в Prometheus. Избегайте пробелов и спецсимволов.
- **Порядок важен**: первое совпавшее regex-правило выигрывает (first match wins).
- Значения `User-Agent`, не попавшие ни под один regex → `ua_type="other"`.
- Если `SIP_EXPORTER_USER_AGENTS_CONFIG` не задан → все метрики используют `ua_type="other"`.

**Рекомендации:**
- Группируйте шаблоны по **семейству устройств** (Yealink SIP-T46S, SIP-T42S → оба совпадают с `^Yealink`).
- Используйте широкие шаблоны для семейств, узкие — для проблемных моделей.
- Типичные категории: IP-телефоны (Yealink, Grandstream, Cisco), софтфоны (MicroSIP, Zoiper, Linphone), серверы (Asterisk, Kamailio, FreeSWITCH), SBC.
- Заголовок `User-Agent` извлекается из всех SIP-пакетов (запросы и ответы). Однако SIP-ответы обычно используют заголовок `Server` вместо `User-Agent`, поэтому на практике только запросы дают осмысленную классификацию.

### Алгоритм разрешения

Связанные ответы INVITE/REGISTER наследуют `ua_type` запроса. Другие счётчики ответов используют User-Agent конкретного пакета; метрики задержек и жизненного цикла используют сохранённый контекст:

```
1. Поступает SIP-запрос (INVITE/REGISTER/OPTIONS):
   - Заголовок User-Agent извлекается из SIP-пакета
   - Значение сопоставляется с настроенными regex-шаблонами (first match wins)
   - Если нет совпадения → ua_type="other"
   - ua_type сохраняется в трекере по Call-ID (вместе с carrier)

2. Поступает SIP-ответ:
   - Для INVITE/REGISTER ua_type извлекается из трекера по Call-ID
   - Ответы на INVITE → ua_type из inviteTracker
   - Ответы на REGISTER → ua_type из registerTracker
   - OPTIONS: ua_type из optionsTracker только для ORD; счётчики ответов — по заголовку
   - Если запись в трекере истекла (TTL 60с) → fallback на User-Agent пакета ответа
   - Если в ответе нет User-Agent → ua_type="other"

3. Жизненный цикл диалога:
   - Диалог создаётся с ua_type из INVITE-трекера
   - BYE 200 OK → ua_type из записи диалога
   - Истечение Session-Expires → ua_type из записи диалога
```

### Семантика ua_type по метрикам

| Метрика | Источник UA type | Значение |
|---------|-----------------|----------|
| `invite_total{ua_type}` | User-Agent из INVITE | Сколько вызовов инициировал этот тип устройств |
| `200_total{ua_type}` | INVITE/REGISTER: трекер; иначе заголовок пакета | Сколько 200 OK для транзакций этого типа устройств |
| `sessions{ua_type}` | Трекер INVITE → диалог | Активные диалоги от этого типа устройств |
| SER, SEER, ISA, SCR, ASR, NER | Трекер INVITE | Качество вызовов от этого типа устройств |
| RRD | Трекер REGISTER | Задержка регистрации для этого типа устройств |
| TTR | Трекер INVITE | Время до первого ответа для этого типа устройств |
| PDD | Трекер INVITE | Post Dial Delay для этого типа устройств |
| SPD | Диалог (ua_type из INVITE) | Длительность сессий от этого типа устройств |
| ORD | Трекер OPTIONS | Задержка ответа OPTIONS для этого типа устройств |
| LRD | Трекер REGISTER | Задержка редиректа регистрации для этого типа устройств |
| `system_error_total` | Без ua_type | Системные ошибки |
| `packets_total` | Без ua_type | Учтённые SIP-пакеты, кроме распознанных повторных INVITE |

### Пример сценария

```
Конфигурация:
  ua_type patterns:
    - regex: '(?i)^Yealink'     → label: yealink
    - regex: '(?i)^Grandstream' → label: grandstream

Сценарий: телефон Yealink звонит через SIP-платформу

Пакет                        | User-Agent              | ua_type           | Источник
INVITE                       | Yealink SIP-T46S 66.15  | yealink           | заголовок → трекер
100 Trying                   | (нет / Server header)   | yealink           | inviteTracker
200 OK                       | (нет / Server header)   | yealink           | inviteTracker
ACK                          | Yealink SIP-T46S 66.15  | yealink           | заголовок (запрос)
BYE                          | Yealink SIP-T46S 66.15  | yealink           | заголовок (запрос)
200 OK to BYE                | (нет / Server header)   | other             | заголовок ответа; завершение — yealink

Результат:
  invite_total{carrier="...",ua_type="yealink"} += 1
  sessions{carrier="...",ua_type="yealink"} = N
  SER{carrier="...",ua_type="yealink"} корректен
  SPD{carrier="...",ua_type="yealink"} зафиксирован

INVITE от Grandstream с "Grandstream GXP2160" → ua_type="grandstream"
Неизвестное устройство "SomeUnknownClient/1.0" → ua_type="other"
Нет заголовка User-Agent вообще               → ua_type="other"
```

**Аналитический смысл:** `ua_type` представляет **тип устройства инициатора вызова**. Это соответствует:
- Траблшутингу по семейству устройств («У Yealink низкий SER»)
- Детекции проблем прошивки («конкретная модель получает 503»)
- Планированию ёмкости по типу устройств («сколько вызовов от мобильных софтфонов?»)

### Комбинированный анализ carrier + ua_type

Оба лейбла работают вместе для двумерного анализа:

```promql
# SER по оператору И типу устройства
sip_exporter_ser

# SER для телефонов Yealink на carrier-a
sip_exporter_ser{carrier="carrier-a",ua_type="yealink"}

# Сравнение Yealink vs Grandstream у одного оператора
sip_exporter_ser{carrier="carrier-a",ua_type="yealink"}
  - ignoring (ua_type) sip_exporter_ser{carrier="carrier-a",ua_type="grandstream"}

# Активные сессии по типам устройств (по всем операторам)
sum by (ua_type) (sip_exporter_sessions)

# Rate INVITE по оператору и типу устройства
sum by (carrier, ua_type) (rate(sip_exporter_invite_total[5m]))
```

---

## Лейблы геообогащения

SIP Exporter обогащает метрики географическим контекстом, используя **двухметодную модель**:

| Измерение | Метод | Основа | Лейблы |
|-----------|-------|--------|--------|
| **Страна источника** (откуда идёт вызов) | GeoIP-поиск по IP источника | MaxMind GeoLite2-Country DB | `source_country` |
| **Страна назначения** (куда идёт вызов) | Префикс номера E.164 | Встроенная таблица (Google libphonenumber, Apache 2.0) | `destination_country` |

GeoIP для IP источника, префикс номера для назначения — два независимых метода, каждый оптимальный для своей задачи.

### source_country

**Приоритет разрешения:**

```
1. carrier.country  →  если у оператора есть поле "country" в carriers.yaml, оно в приоритете
2. GeoIP(srcIP)     →  поиск по MaxMind GeoLite2-Country для IP источника
3. "unknown"        →  fallback, если ни то, ни другое недоступно
```

- **carrier.country** (кураторский, авторитетный): укажите `country: "RU"` у оператора в `carriers.yaml` — переопределяет GeoIP для всех IP из CIDR этого оператора
- **GeoIP**: требуется `GeoLite2-Country.mmdb` (скачать с [maxmind.com](https://www.maxmind.com)). Приватные IP (RFC 1918: `10.x`, `172.16-31.x`, `192.168.x`) не дают результата в MaxMind — используйте `carrier.country` для enterprise/contact-center
- **Без GeoIP-БД**: все лейблы `source_country` — `"unknown"`, если не задан `carrier.country` — нулевая дополнительная кардинальность

**Конфиг:**

| Переменная | По умолчанию | Описание |
|------------|--------------|----------|
| `SIP_EXPORTER_GEOIP_COUNTRY_DB` | (пусто = выключено) | Путь к `GeoLite2-Country.mmdb` |

**Влияние на кардинальность:** ~250 ISO alpha-2 кодов. С выключенным GeoIP и без `carrier.country` метрики с `source_country` используют `source_country="unknown"` — та же кардинальность, что и без лейбла.

### destination_country

**Логика разрешения:**

```
1. Номер начинается с "+" или "00"  →  E.164 longest-prefix match (напр. "+7495..." → RU)
2. Иначе, если задан LOCAL_COUNTRY_CODE  →  используется этот код (fallback для внутренних номеров)
3. Иначе                             →  "unknown"
```

- **Таблица E.164** встроена в бинарник (сгенерирована из Google libphonenumber `PhoneNumberMetadata.xml`, Apache 2.0). **Не требует скачивания БД** — в отличие от GeoIP
- Корректно обрабатывает мультинациональные коды: `+1212...`→US, `+1416...`→CA (Торонто), `+7727...`→KZ (Алматы), `+7495...`→RU
- `destination_country` доступен у `invite_total`, `invite_200_total` и `billable_seconds_total`. У счётчиков ответов, SER/SCR и RTP этого лейбла нет.

**Конфиг:**

| Переменная | По умолчанию | Описание |
|------------|--------------|----------|
| `SIP_EXPORTER_LOCAL_COUNTRY_CODE` | (пусто = выкл.) | ISO alpha-2 код для внутренних номеров без международного префикса (напр. `"RU"`, `"US"`) |

**Пример:**
```
# INVITE на +74951234567 (Москва) с включённым GeoIP
sip_exporter_invite_total{carrier="carrier-a",ua_type="yealink",source_country="RU",direction="inbound",destination_country="RU",caller_host="10.1.5.20",called_host="sip.operator.com",iface="ens3"} 100

# INVITE на +442071838750 (Лондон)
sip_exporter_invite_total{...,destination_country="GB"} 50
```

### caller_host / called_host

Хост-часть SIP URI из заголовков `From` и `To` соответственно. Извлекается при разборе пакета из `<sip:user@host:port>`.

- Может быть IP-адресом (`10.1.5.20`) или доменным именем (`sip.example.com`)
- **Только для INVITE**: появляются только на `invite_total` и `invite_200_total`
- **Opt-in** (`SIP_EXPORTER_HOST_LABELS`, по умолчанию `false`): выключены по умолчанию, т.к. количество уникальных эндпоинтов не ограничено. В выключенном состоянии оба лейбла пусты (нулевая кардинальность). Включайте только в доверенных развёртываниях с ограниченным числом эндпоинтов — см. [Безопасность](SECURITY.ru.md#данные-в-лейблах-prometheus).

**Конфиг:**

| Переменная | По умолчанию | Описание |
|------------|--------------|----------|
| `SIP_EXPORTER_HOST_LABELS` | `false` | Включить `caller_host`/`called_host` на `invite_total` / `invite_200_total`. По умолчанию выключено (неограниченная кардинальность). |

### iface

Имя сетевого интерфейса (напр. `ens3`, `tun0`, `lo`), на котором захвачен пакет. Берётся из `SIP_EXPORTER_INTERFACE` — каждый мониторимый NIC создаёт отдельные серии метрик.

- **Метрики**: `invite_total`, `invite_200_total`, `socket_packets_received_total`, `socket_packets_dropped_total`
- **Всегда включён** (без config-toggle): лейбл заполняется всегда, когда экспортёр захватывает трафик
- **Кардинальность**: +1 серия на NIC на метрику (пренебрежимо мало — обычно 1–3 NIC)
- **Use case**: пер-NIC аномалии (rate отброса на одном интерфейсе, INVITE-флуд на другом), агрегация по IP на одном NIC

**Примеры PromQL:**
```promql
# Rate INVITE по интерфейсам
sum by (iface) (rate(sip_exporter_invite_total[5m]))

# Rate отброса на конкретном NIC
rate(sip_exporter_socket_packets_dropped_total{iface="ens3"}[5m])
```

### Лейбл direction

Лейбл `direction` классифицирует трафик как `inbound` или `outbound` с точки зрения сервера. Он определяется автоматически по полю `pkttype` ядра — **без конфигурации**.

**Как это работает:**

Ядро Linux присваивает каждому пакету `pkttype` при доставке в AF_PACKET-сокет:

| pkttype | Значение | Направление запроса | Направление ответа |
|---------|----------|---------------------|--------------------|
| `PACKET_HOST` (0) | Пакет, пришедший на наш интерфейс (RX) | `inbound` | `outbound` |
| `PACKET_OUTGOING` (4) | Пакет, отправленный нами (TX) | `outbound` | `inbound` |

Для ответов направление инвертируется: ответ, пришедший на наш интерфейс, означает, что это ответ на наш исходящий запрос, и наоборот. Ответы на INVITE наследуют направление от исходного INVITE через invite-трекер, обеспечивая согласованность в пределах вызова.

**Семантика:**

- `inbound` — кто-то звонит нам (входящие вызовы, регистрации от устройств, OPTIONS от пиров)
- `outbound` — мы звоним вовне (исходящие вызовы, исходящие регистрации, исходящие OPTIONS)

Метрики диалога, RTP/RTCP и связанные ответы на INVITE наследуют направление исходного INVITE. Счётчики отдельных SIP-запросов используют направление конкретного пакета: например, BYE от отвечающей стороны может иметь другое значение `direction`.

**Требования:**

- `SIP_EXPORTER_IGNORE_OUTGOING=false` (по умолчанию) — должны захватываться и RX-, и TX-пакеты. При `IgnoreOutgoing=true` TX-пакеты фильтруются и `direction` схлопывается в `inbound` для всех вызовов (только ответы появляются как `outbound` из-за инверсии).
- На loopback (`lo`) обычно используется `IgnoreOutgoing=true` для предотвращения дублирования пакетов, что означает, что `direction` не может различить inbound/outbound. Для осмысленного анализа направления используйте физический NIC или veth-пару.

**Примеры PromQL:**
```promql
# ASR отдельно для входящих и исходящих вызовов
# example: asr-direction
100 * (
  sum by (direction) (rate(sip_exporter_invite_200_total[5m]))
  or 0 * sum by (direction) (rate(sip_exporter_invite_total[5m]))
) / sum by (direction) (rate(sip_exporter_invite_total[5m]))

# Rate INVITE по направлениям
sum by (direction) (rate(sip_exporter_invite_total[5m]))

# Доля неудач входящих вызовов
sum(rate(sip_exporter_480_total{direction="inbound"}[5m]))
  / sum(rate(sip_exporter_invite_total{direction="inbound"}[5m]))
```

**Влияние на кардинальность:** +1 лейбл × 2 значения = 2× комбинаций. Типично: 5 операторов × 3 UA-типов × 10 стран × 2 направления = 300 серий на метрику.

### SER по направлению (PromQL)

Ratio-метрики (SER, SEER, ISA, SCR) несут `source_country`, но **не** `destination_country` (контроль кардинальности). Чтобы вычислить SER для конкретного направления, используйте PromQL на сырых счётчиках INVITE:

```promql
# SER для вызовов в Россию = успешные / общие INVITE
# (аппроксимация: 3xx не исключаются — см. примечание ниже)
sum(rate(sip_exporter_invite_200_total{destination_country="RU"}[5m]))
  / sum(rate(sip_exporter_invite_total{destination_country="RU"}[5m])) * 100

# Rate INVITE по странам назначения
sum by (destination_country) (rate(sip_exporter_invite_total[5m]))

# Топ-10 стран назначения по объёму вызовов
topk(10, sum by (destination_country) (rate(sip_exporter_invite_total[5m])))
```

> **Почему без исключения 3xx?** Строгий SER (по формуле в [Session Establishment Ratio (SER)](#session-establishment-ratio-ser)) вычитает 3xx-ответы из знаменателя. Но `invite_3xx_total` **не** несёт `destination_country`, поэтому редиректы нельзя разделить по направлению в PromQL. Используется аппроксимация (200 OK / общие INVITE); для большинства развёртываний доля 3xx невелика и разница пренебрежимо мала.

---

`sip_exporter_packets_total`: количество SIP-пакетов, учтённых обработчиками запросов и ответов. Распознанные повторные INVITE учитываются отдельно в `sip_retransmission_total` и не увеличивают этот счётчик. **Без лейблов.**

## Активные сессии

`sip_exporter_sessions{carrier="...",ua_type="..."}`: количество активных SIP-диалогов (RFC 3261).

**Как считаются диалоги:**
- Диалог создаётся при получении ответа `200 OK` на запрос `INVITE`
- Диалог идентифицируется кортежем: `{Call-ID, From tag, To tag}`
- Диалог завершается при получении ответа `200 OK` на запрос `BYE`
- Формат ID диалога: `{call-id}:{min-tag}:{max-tag}` (теги отсортированы лексикографически)
- Re-INVITE (INVITE внутри существующего диалога) **обновляет** таймер Session-Expires диалога без создания нового диалога или инкремента `invite_total`
- Диалоги очищаются, когда:
  - Получен `200 OK` на `BYE` (нормальное завершение)
  - Достигнут таймаут Session-Expires (RFC 4028)
- Таймаут по умолчанию: 1800 секунд (30 мин), если заголовок `Session-Expires` отсутствует
- Очистка выполняется каждую 1 секунду

## Метрики SIP-запросов

`sip_exporter_invite_total{carrier="...",ua_type="..."}`: общее количество полученных SIP INVITE-запросов. Re-INVITE (INVITE внутри существующего диалога) **исключаются** — см. `reinvite_total` ниже.  
`sip_exporter_reinvite_total{carrier="...",ua_type="..."}`: общее количество re-INVITE-запросов (INVITE внутри уже установленного диалога, RFC 3261 §14). Re-INVITE обновляют таймер Session-Expires без создания нового диалога и не искажают SER/SCR/ASR.  
`sip_exporter_register_total{carrier="...",ua_type="..."}`: общее количество полученных SIP REGISTER-запросов.  
`sip_exporter_options_total{carrier="...",ua_type="..."}`: общее количество полученных SIP OPTIONS-запросов.  
`sip_exporter_cancel_total{carrier="...",ua_type="..."}`: общее количество полученных SIP CANCEL-запросов.  
`sip_exporter_bye_total{carrier="...",ua_type="..."}`: общее количество полученных SIP BYE-запросов.  
`sip_exporter_ack_total{carrier="...",ua_type="..."}`: общее количество полученных SIP ACK-запросов.  
`sip_exporter_publish_total{carrier="...",ua_type="..."}`: общее количество полученных SIP PUBLISH-запросов.  
`sip_exporter_prack_total{carrier="...",ua_type="..."}`: общее количество полученных SIP PRACK-запросов.  
`sip_exporter_notify_total{carrier="...",ua_type="..."}`: общее количество полученных SIP NOTIFY-запросов.  
`sip_exporter_subscribe_total{carrier="...",ua_type="..."}`: общее количество полученных SIP SUBSCRIBE-запросов.  
`sip_exporter_refer_total{carrier="...",ua_type="..."}`: общее количество полученных SIP REFER-запросов.  
`sip_exporter_info_total{carrier="...",ua_type="..."}`: общее количество полученных SIP INFO-запросов.  
`sip_exporter_update_total{carrier="...",ua_type="..."}`: общее количество полученных SIP UPDATE-запросов.  
`sip_exporter_message_total{carrier="...",ua_type="..."}`: общее количество полученных SIP MESSAGE-запросов.

`sip_exporter_sip_retransmission_total{carrier="...",ua_type="...",direction="...",method="INVITE"}` *(counter)*: общее количество ретранслированных SIP-запросов, обнаруженных через Timer A (RFC 3261 §17.1.1.2). Ретрансляция идентифицируется, когда дубликат INVITE с тем же Call-ID приходит в пределах окна TTL invite-трекера (60с) без активного диалога. Сейчас только для INVITE; лейбл `method` зарезервирован для будущего обобщения на REGISTER/OPTIONS.

`sip_exporter_invite_200_total{carrier,ua_type,source_country,direction,destination_country,caller_host,called_host,iface}`: общее количество ответов `200 OK` на INVITE-запросы (успешные установления вызовов). Это числитель для [SER по направлению](#ser-по-направлению-promql) в PromQL. Несёт полный набор из 8 лейблов — как `invite_total`, включая `iface`.

`sip_exporter_invite_3xx_total{carrier,ua_type,source_country,direction}`: общее количество принятых первых финальных ответов `3xx` на исходные INVITE-транзакции. Повторные и forked финальные ответы, re-INVITE и ответы на другие SIP-методы исключаются. Используйте этот счётчик вместе с `invite_total` и `invite_200_total`, чтобы рассчитывать оконный SER с той же семантикой редиректов, что и `sip_exporter_ser`.

## Метрики SIP-ответов (по кодам статуса)

`sip_exporter_100_total{carrier="...",ua_type="..."}`: общее количество ответов SIP 100 Trying.  
`sip_exporter_180_total{carrier="...",ua_type="..."}`: общее количество ответов SIP 180 Ringing.  
`sip_exporter_181_total{carrier="...",ua_type="..."}`: общее количество ответов SIP 181 Call Is Being Forwarded.  
`sip_exporter_182_total{carrier="...",ua_type="..."}`: общее количество ответов SIP 182 Queued.  
`sip_exporter_183_total{carrier="...",ua_type="..."}`: общее количество ответов SIP 183 Session Progress.  
`sip_exporter_200_total{carrier="...",ua_type="..."}`: общее количество ответов SIP 200 OK.  
`sip_exporter_202_total{carrier="...",ua_type="..."}`: общее количество ответов SIP 202 Accepted.  
`sip_exporter_300_total{carrier="...",ua_type="..."}`: общее количество ответов SIP 300 Multiple Choices.  
`sip_exporter_302_total{carrier="...",ua_type="..."}`: общее количество ответов SIP 302 Moved Temporarily.  
`sip_exporter_400_total{carrier="...",ua_type="..."}`: общее количество ответов SIP 400 Bad Request.  
`sip_exporter_401_total{carrier="...",ua_type="..."}`: общее количество ответов SIP 401 Unauthorized.  
`sip_exporter_403_total{carrier="...",ua_type="..."}`: общее количество ответов SIP 403 Forbidden.  
`sip_exporter_404_total{carrier="...",ua_type="..."}`: общее количество ответов SIP 404 Not Found.  
`sip_exporter_405_total{carrier="...",ua_type="..."}`: общее количество ответов SIP 405 Method Not Allowed.  
`sip_exporter_proxy_authentication_required_total{carrier="...",ua_type="..."}`: общее количество ответов SIP 407 Proxy Authentication Required.  
`sip_exporter_408_total{carrier="...",ua_type="..."}`: общее количество ответов SIP 408 Request Timeout.  
`sip_exporter_480_total{carrier="...",ua_type="..."}`: общее количество ответов SIP 480 Temporarily Unavailable.  
`sip_exporter_481_total{carrier="...",ua_type="..."}`: общее количество ответов SIP 481 Dialog/Transaction Does Not Exist.  
`sip_exporter_486_total{carrier="...",ua_type="..."}`: общее количество ответов SIP 486 Busy Here.  
`sip_exporter_487_total{carrier="...",ua_type="..."}`: общее количество ответов SIP 487 Request Terminated.  
`sip_exporter_488_total{carrier="...",ua_type="..."}`: общее количество ответов SIP 488 Not Acceptable Here.  
`sip_exporter_500_total{carrier="...",ua_type="..."}`: общее количество ответов SIP 500 Server Internal Error.  
`sip_exporter_501_total{carrier="...",ua_type="..."}`: общее количество ответов SIP 501 Not Implemented.  
`sip_exporter_502_total{carrier="...",ua_type="..."}`: общее количество ответов SIP 502 Bad Gateway.  
`sip_exporter_503_total{carrier="...",ua_type="..."}`: общее количество ответов SIP 503 Service Unavailable.  
`sip_exporter_504_total{carrier="...",ua_type="..."}`: общее количество ответов SIP 504 Server Time-out.  
`sip_exporter_600_total{carrier="...",ua_type="..."}`: общее количество ответов SIP 600 Busy Everywhere.  
`sip_exporter_603_total{carrier="...",ua_type="..."}`: общее количество ответов SIP 603 Decline.  
`sip_exporter_604_total{carrier="...",ua_type="..."}`: общее количество ответов SIP 604 Does Not Exist Anywhere.  
`sip_exporter_606_total{carrier="...",ua_type="..."}`: общее количество ответов SIP 606 Not Acceptable.  

## Здоровье регистраций

Метрики регистраций отслеживают полный жизненный цикл SIP-регистраций (RFC 3261 §10): исходы успеха/неудачи, вычисляемый success ratio и количество активных регистраций. Все разбиты по `carrier,ua_type,source_country,direction`.

| Метрика | Тип | Лейблы | Описание |
|---------|-----|--------|----------|
| `sip_exporter_register_success_total` | counter | `carrier,ua_type,source_country,direction` | Ответы REGISTER со статусом `200 OK` |
| `sip_exporter_register_failure_total` | counter | `carrier,ua_type,source_country,direction,code` | Ответы REGISTER со статусом `3xx/4xx/5xx/6xx`, по коду |
| `sip_exporter_register_success_ratio` | gauge | `carrier,ua_type,source_country,direction` | `200 OK / (200 OK + терминальные ошибки) × 100` |
| `sip_exporter_active_registrations` | gauge | `carrier,ua_type,source_country,direction` | Активные регистрации (отслеживание по Expires-TTL) |

### register_success_ratio

```
register_success_ratio = (REGISTER → 200 OK) / (REGISTER → 200 OK + терминальные ошибки) × 100
```

- **Терминальные ошибки** = не-200 ответы **за исключением** `401 Unauthorized` и `407 Proxy Authentication Required` (это challenge digest-auth — нормальная часть хендшейка регистрации, а не реальные ошибки) и `3xx` редиректов.
- Исключение challenge-ответов делает ratio осмысленным на системах с SIP digest-auth: здоровый auth-флоу (`REGISTER → 401 → REGISTER+creds → 200 OK`) даёт ratio около 100%, а не ~50%.
- Не определено (эмитит `0`), если не было ни успешных, ни терминально-неудачных регистраций.

> **Примечание:** `register_failure_total{code}` считает **все** не-1xx/не-2xx ответы, включая `401`/`407`. Поэтому сумма по кодам превышает количество ошибок, используемое в знаменателе ratio. Используйте `register_failure_total{code="401"}` для детекции brute-force (см. [ALERTING.ru.md](ALERTING.ru.md)), и `register_success_ratio` для общего здоровья регистраций.

### active_registrations

- Инкрементируется при каждом `REGISTER → 200 OK`, с ключом по Address-of-Record (`user@host` из URI заголовка `From`).
- Каждая запись имеет TTL из заголовка `Expires` (RFC 3261 §20.19); по умолчанию **3600 с**, если отсутствует.
- **Обновление** (тот же AOR, новый `200 OK`) обновляет TTL — **не** создаёт дубликат.
- Записи удаляются фоновой очисткой (каждую 1 с) по истечении TTL; gauge обновляется соответственно.

**Примеры PromQL:**
```promql
# Success ratio регистраций по операторам
sip_exporter_register_success_ratio

# Активные регистрации во времени (rate churn)
rate(sip_exporter_register_success_total[5m])

# Топ кодов ошибок
topk(5, sum by (code) (rate(sip_exporter_register_failure_total[5m])))
```

## Детекция фрода

Сигналы фрода отмечают успешные регистрации множества аккаунтов с одного IP, смену страны регистрации, всплески INVITE и отсутствие RTP со стороны ответа. Они требуют проверки оператором и не доказывают мошенничество. Сигнальные счётчики имеют лейблы `carrier,source_country,direction`. FAS дополнительно наследует `ua_type` исходного INVITE — тип устройства инициатора вызова, а не отвечающего устройства.

| Метрика | Тип | Лейблы | Описание |
|---------|-----|--------|----------|
| `sip_exporter_register_country_change_total` | counter | `carrier,source_country,direction` | Количество смен страны регистрации (сигнал перехвата аккаунта) |
| `sip_exporter_register_scan_total` | counter | `carrier,source_country,direction` | Сигналы сканирования регистраций (один IP регистрирует N+ уникальных AOR за окно) |
| `sip_exporter_invite_burst_total` | counter | `carrier,source_country,direction` | Сигналы всплеска INVITE (один IP отправляет N+ INVITE за окно) |
| `sip_exporter_fas_calls_total` | counter | `carrier,ua_type,source_country,direction` | Подозрение на False Answer Supervision: 200 OK на диалоге с media-эндпоинтами, но без RTP в течение threshold |

### register_country_change_total

Инкрементируется, когда успешная REGISTER 200 OK приходит из **другой страны источника**, чем предыдущая регистрация для того же AOR (Address-of-Record). AOR извлекается из URI заголовка `From`.

- Первая регистрация AOR **не** триггерит сигнал (нет baseline)
- Обновление из той же страны **не** триггерит сигнал
- Пустая предыдущая страна (GeoIP выключен при первой регистрации) **не** триггерит сигнал

```promql
# Всплески перехвата аккаунтов
increase(sip_exporter_register_country_change_total[5m]) > 0
or
(sip_exporter_register_country_change_total > 0
  unless sip_exporter_register_country_change_total offset 5m)
```

### register_scan_total

Инкрементируется для каждого события регистрации с одного IP, когда количество уникальных AOR (Address of Record) в течение настроенного `window` достигает или превышает `threshold`. Счётчик растёт непрерывно во время атаки, что делает `rate()` эффективным для алертинга.

| Параметр | Переменная окружения | По умолчанию |
|----------|---------------------|--------------|
| Порог | `SIP_EXPORTER_FRAUD_REGISTER_SCAN_THRESHOLD` | `10` |
| Окно | `SIP_EXPORTER_FRAUD_REGISTER_SCAN_WINDOW` | `60s` |

```promql
# Атаки перечисления регистраций
rate(sip_exporter_register_scan_total[5m])
```

### invite_burst_total

Инкрементируется для каждого **INVITE-запроса** (без re-INVITE) с одного IP, когда количество INVITE в течение настроенного `window` достигает или превышает `threshold`. Счётчик растёт непрерывно во время всплеска, что делает `rate()` эффективным для алертинга.

| Параметр | Переменная окружения | По умолчанию |
|----------|---------------------|--------------|
| Порог | `SIP_EXPORTER_FRAUD_INVITE_BURST_THRESHOLD` | `100` |
| Окно | `SIP_EXPORTER_FRAUD_INVITE_BURST_WINDOW` | `60s` |

```promql
# Toll fraud или DDoS через флуд INVITE
rate(sip_exporter_invite_burst_total[5m])
```

### fas_calls_total

Инкрементируется, когда вызов **ответил** (не-re-INVITE 200 OK на диалоге, зарегистрировавшем media-энпоинты из SDP), но **нет answer-side RTP** — сигнал False Answer Supervision. Отвечающая сторона стартует биллинг, не доставляя медиа.

Отличается от `sessions_missing_rtp_total`, которая вычисляется на teardown диалога. FAS срабатывает либо в periodic sweep после настроенного threshold (и grace DTLS-SRTP, если применимо), либо на BYE после независимого floor 3s.

- Pending-запись создаётся на 200 OK (только если SDP зарегистрировал ≥1 media-эндпоинт; held SDP `c=0.0.0.0` исключён — медиа не ожидается).
- Для подтверждения медиа нужны **минимум два RTP-пакета одного потока с продвижением номера последовательности**. Дубликат первого пакета не учитывается.
- На BYE вызов без медиа репортится, если answer→BYE не менее 3s; более короткие вызовы сбрасываются без сигнала. Истечение Session-Expires сбрасывает pending-запись.

| Конфиг | Env var | По умолчанию |
|--------|---------|--------------|
| Sweep threshold | `SIP_EXPORTER_FRAUD_FAS_THRESHOLD` | `10s` |

```promql
# False Answer Supervision — ответившие вызовы, не понёсшие медиа
rate(sip_exporter_fas_calls_total[5m])
```

#### Ограничения FAS

Эвристика использует SIP-сигнализацию и наблюдаемый RTP, но не декодирует аудио. Она выявляет ответившие вызовы без ожидаемого медиапотока, а не доказывает мошенничество. Распознавание гудков или тишины внутри полученного аудио в её возможности не входит. Известные ограничения:

- **Adversarial-обход принципиален.** Сторона, контролирующая отвечающий эндпоинт, может послать короткий RTP-буст (≥2 пакета), чтобы отменить сигнал. Gate ≥2 пакетов только поднимает планку против случайных/совпадающих сбросов, но не против целенаправленного атакующего.
- **Направление RTP.** Если в offer из INVITE есть доступные для захвата адреса,
  экспортёр сверяет с ними адрес и порт назначения RTP. Если offer получен, но ни один
  адрес не доступен для захвата, источник RTP должен совпасть с адресом и портом из
  answer. Пакеты вызывающего на этот адрес не снимают FAS. В таком случае NAT,
  меняющий IP или порт источника отвечающей стороны, может вызвать ложное срабатывание.
  Если offer не попал в кэш, FAS может снять связанный с диалогом поток любого направления.
- **DTLS-SRTP grace (только sweep-path).** Если answer SDP несёт `a=fingerprint` (RFC 4572) или `a=crypto:` (RFC 4568 SDES), sweep-deadline получает per-call grace (`fasSRTPGrace`, 15 с) поверх базового threshold. BYE-path использует `fasByeFloor` (3 с) независимо от SRTP — фейковый `a=fingerprint` не должен позволить мошеннику уйти от детекции, бросив трубку в окне grace. Tradeoff: WebRTC-вызов, у которого упал ICE и абонент положил трубку через 3 с, может дать false positive.
- **Короткие dead-air вызовы — репорт на BYE.** Вызов, ответивший без answer-side RTP и завершённый BYE раньше sweep-threshold, репортится на teardown при answer→BYE ≥ `fasByeFloor` (3 с) — покрывает частый FAS-паттерн, когда абонент бросает трубку на dead air. Более короткие вызовы (немедленный abandon) исключаются.
- **Согласованное медиа.** При re-INVITE экспортёр снимает ожидающую проверку FAS, только если
  все аудиосекции совпадают по исходному номеру `m=` и ответ для каждой задаёт `inactive`
  или отклоняет её нулевым портом (например, `m=audio 0 RTP/AVP 8`). При пропуске секции,
  ошибке в строке `m=audio` или конфликте направлений проверка сохраняется. К ошибкам относятся
  обрезанная строка `m=audio 0`, неверная запись протокола вроде `RTP//AVP`, недопустимый формат
  и выход диапазона портов за 65535. Каждый формат RTP должен быть десятичным номером типа
  полезной нагрузки от 0 до 127. Для RTP учитываются пары портов RTP/RTCP, поэтому `65534/2`
  выходит за границу для RTP, но допустим для двух последовательных портов UDP без RTP.
  Возобновление аудио не запускает проверку заново. При активном ответе `recvonly`
  возможен ложный FAS, поскольку детектор по-прежнему ожидает RTP со стороны ответа.
- **Захват IPv4.** Аудиосекции с доменным именем, IPv6-адресом или диапазоном портов вроде
  `5010/2` участвуют в согласовании. Активная пара сохраняет ожидающую проверку FAS, даже если
  оба эндпоинта недоступны для захвата. Для RTP/RTCP экспортёр регистрирует только IPv4-эндпоинты
  с одиночным портом и использует адрес из `o=` лишь при отсутствии `c=` и в сессии, и в медиасекции.
  Если при установлении диалога нет доступных эндпоинтов, проверка FAS не запускается.
- **Без аудио-анализа.** Fraudster, стримящий тишину или comfort noise, проходит проверку media-established.
- **Зависимость от полноты захвата RTP.** Достоверность FAS = полнота захвата RTP. SIP-батчи ожидают свободной ёмкости userspace-очереди; admission RTP работает без блокировки и отклоняет пакеты, когда ёмкости недостаточно или уже ожидающий SIP-батч имеет приоритет (`rtp_dropped_total`). Коррелируйте `rate(sip_exporter_rtp_dropped_total[5m])` с `fas_calls_total` перед алертом — всплеск дропов при высоком трафике может вызвать ложные FAS-позитивы (теряется answer-side RTP).
- **Ложные срабатывания при одностороннем медиа.** Легитимная отвечающая сторона, которая только принимает RTP, может вызвать FAS. Учитывайте такие сервисы при маршрутизации алертов; фильтрация по конкретному сервису возможна только при наличии идентифицирующих его лейблов.

## Мониторинг ёмкости

| Метрика | Тип | Лейблы | Описание |
|---------|-----|--------|----------|
| `sip_exporter_sessions_limit` | gauge | `carrier` | Настроенный лимит одновременных сессий на оператора (из YAML-конфига) |
| `sip_exporter_sessions_utilization` | gauge | `carrier` | Утилизация сессий как процент от лимита (0–100, с ограничением) |

### Конфигурация

Создайте YAML-файл и укажите путь через `SIP_EXPORTER_SESSIONS_LIMITS`:

```yaml
sessions_limits:
  - carrier: "beeline"
    limit: 500
  - carrier: "mts"
    limit: 1000
```

- Утилизация обновляется периодически, примерно раз в секунду: `active_sessions(carrier) / limit × 100`; scrape возвращает последнее значение.
- Ограничено 100 (переполнение показывается как 100, а не >100) — это скрывает тяжесть переподписки; используйте raw gauge `sip_exporter_sessions` для детекции крайнего превышения
- Операторы без настроенного лимита пропускаются (gauge не эмитится)
- Операторы с `limit: 0` также пропускаются (рассматривается как «без лимита», а не «0% / блокирован»)
- Операторы с 0 активных сессий показывают 0% утилизации

```promql
# Запас ёмкости по операторам
100 - sip_exporter_sessions_utilization

# Операторы на грани исчерпания ёмкости
sip_exporter_sessions_utilization > 90
```

## Счётчики коротких вызовов

`sip_exporter_short_calls_total{carrier="...",ua_type="...",source_country="...",direction="...",threshold="20|60|180"}` *(counter)*: завершённые сессии с длительностью меньше порога (20, 60 или 180 секунд). Одна сессия может инкрементировать несколько порогов (напр., 15-секундный вызов инкрементирует `threshold="20"`, `"60"` и `"180"`). Короткие вызовы свидетельствуют о брошенных вызовах, плохом качестве или потенциальном toll-fraud.

**Примеры PromQL:**
```promql
# Rate коротких вызовов (< 20с) как процент завершённых сессий
# example: short-call-percent
rate(sip_exporter_short_calls_total{threshold="20"}[5m]) / ignoring (threshold) rate(sip_exporter_sdc_total[5m]) * 100

# Абсолютное количество вызовов короче 60с по операторам
sum by (carrier) (increase(sip_exporter_short_calls_total{threshold="60"}[1h]))
```

## Минуты трафика по направлению

`sip_exporter_billable_seconds_total{carrier="...",destination_country="...",direction="..."}` *(counter)*: суммарные секунды завершённых сессий по направлениям, накапливаются при разрыве сессии (BYE 200 OK или истечение Session-Expires). Сессии с `Duration <= 0` (clock-skew, мгновенный разрыв) не учитываются. `destination_country` резолвится из вызываемого номера (E.164 prefix-matching) на этапе INVITE 200 OK и хранится на протяжении жизни диалога.

**Кардинальность:** ~50 операторов × ~250 стран ≈ 12.5K серий (тот же tier, что INVITE-raw).

**Примеры PromQL:**
```promql
# Минуты трафика/мин по направлениям (top-10)
topk(10, sum by (destination_country) (rate(sip_exporter_billable_seconds_total[5m])))

# Средняя длительность завершённых сессий по оператору, минуты (включая истёкшие)
sum by (carrier) (rate(sip_exporter_spd_sum[15m]))
  / sum by (carrier) (rate(sip_exporter_spd_count[15m])) / 60

# Минуты трафика по оператору за час
# example: traffic-minutes
sum by (carrier) (increase(sip_exporter_billable_seconds_total[1h])) / 60
```

Средняя длительность выше относится к завершённым SIP-сессиям и включает истечение по таймауту. Точный ACD по стране назначения недоступен: нет счётчика завершённых сессий с `destination_country`. Деление секунд завершённых сессий на новые ответы INVITE смешивает разные вызовы.

## Метрики RTP-медиа

Метрики RTP-медиа извлекаются из RTP-пакетов, захваченных eBPF-фильтром, и
коррелируются с SIP-диалогами через SDP (медиа IP:port → carrier/ua_type/call-id).
RTP stream-метрики несут лейблы `carrier`, `ua_type`, `codec`, `source_country` и `direction`. Учитывается только RTP,
принадлежащий установленному SIP-диалогу (после 200 OK на INVITE с SDP);
RTP без коррелированного диалога отбрасывается.

> **Семантика измерения:** RTP loss, jitter, PDV и E-model MOS описывают
> пакеты, наблюдённые в этой точке захвата. Разрывы sequence number и
> variation arrival-time могут указывать на транспортную проблему до сенсора,
> но не являются субъективной оценкой абонента и не доказывают end-to-end
> деградацию. До QoE-алертинга считайте растущий rate
> `sip_exporter_socket_packets_dropped_total` или
> `sip_exporter_rtp_dropped_total` отказом качества данных.

`{carrier="...",ua_type="...",codec="...",source_country="..."}` — `codec` — это имя payload type из SDP `a=rtpmap` (напр. `PCMU`, `PCMA`, `opus`) со статичной fallback-таблицей (RFC 3551). `source_country` наследуется от SIP-диалога (разрешается в момент INVITE).

### Направление RTP и наличие потока

`direction` описывает направление SIP-вызова. Метка `media_leg` показывает, куда идёт RTP
относительно исходного INVITE. `caller_to_callee` означает передачу от вызывающей стороны
к вызываемой, `callee_to_caller` — в обратную сторону. Роли сохраняются при re-INVITE
от любой стороны. Соответствие этих ролей абоненту и оператору зависит от топологии.

При совпадении по адресу назначения экспортёр определяет получателя, при совпадении только
по источнику — отправителя. Изученный alias наследует сторону SDP. При неоднозначном SDP,
общих эндпоинтах или конфликте направлений одного потока метка получает значение `unknown`.
Если захват начался в середине диалога, исходная вызывающая сторона остаётся неизвестной
даже после re-INVITE. Ранее экспортированные данные сохраняются.

`sip_exporter_rtp_leg_outcomes_total{carrier,ua_type,source_country,direction,media_leg,result}` *(counter)*
учитывает каждое ожидаемое направление один раз при BYE 200 OK или истечении диалога.
`result="observed"` означает, что в последней медиаревизии сенсор видел хотя бы один пакет
RTP этого направления, даже если поток уже истёк по TTL. Иначе результат равен `missing`.
При `sendrecv` без RTP счётчик регистрирует два пропуска. При согласованной односторонней
передаче учитывается только разрешённое направление. Неактивные, отклонённые и неоднозначные
ревизии исключены. Наличие RTP само по себе не подтверждает слышимость речи.

При согласовании SDP экспортёр создаёт оба счётчика результатов с нулевым значением
для каждого ожидаемого направления. Счётчик потерь появляется при первом пакете RTP.
При пересогласовании существующие серии и их значения сохраняются. Если событие произошло
до первого опроса этой серии Prometheus, `rate()` не учтёт начальный прирост.

Таблица **RTP Quality by Media Direction** показывает потери, p95 джиттера, средний MOS
и долю `observed` среди всех результатов по каждому направлению за выбранное окно.
Без завершённых вызовов для расчёта этой доли нет данных.
После обновления четыре семейства метрик качества могут иметь до трёх серий на каждую
прежнюю серию. Для общих графиков суммируйте `rate` без группировки по `media_leg`.
Таблица направлений исключает старые серии без этой метки.

### Метрики RTP-потоков

`sip_exporter_rtp_packets_total{carrier,ua_type,codec,source_country,direction,media_leg}` *(counter)*: RTP-пакеты, принятые учётом последовательности связанного потока. Дубликаты и пакеты вне порядка учитываются отдельно и не увеличивают этот счётчик. Это не общее число UDP-пакетов на интерфейсе.

`sip_exporter_rtp_packets_lost_total{carrier,ua_type,codec,source_country,direction,media_leg}` *(counter)*: пакеты, обнаруженные как потерянные по разрывам sequence number в RTP.

`sip_exporter_rtp_duplicate_packets_total{carrier,ua_type,codec,source_country,direction}` *(counter)*: дубликаты RTP-пакетов (тот же sequence number, что у предыдущего — ретрансляция или медиа-петля).

`sip_exporter_rtp_out_of_order_total{carrier,ua_type,codec,source_country,direction}` *(counter)*: обнаруженные out-of-order RTP-пакеты (sequence number меньше maxSeq, не дубликат). Высокие значения указывают на сетевые перестановки, которые могут переполнить jitter-буферы.

`sip_exporter_rtp_jitter_milliseconds{carrier,ua_type,codec,source_country,direction,media_leg}` *(histogram, бакеты 0.1..500 мс)*: сглаженный interarrival jitter (RFC 3550 A.8).

`sip_exporter_rtp_pdv_milliseconds{carrier,ua_type,codec,source_country,direction}` *(histogram, бакеты 1..500 мс)*: несглаженное отклонение межпакетных интервалов `|arrivalDelta − tsDelta|`. В отличие от сглаженного jitter, отражает отдельные всплески задержки. Учитываются пакеты, продвигающие последовательность; дубликаты, пакеты вне порядка и первый пакет потока не дают наблюдения PDV. Время прибытия берётся из метаданных ядра (в текущей ветке — TPACKET_V3); отсутствие отметки увеличивает `rtp_kernel_timestamp_missing_total`. Разности интервалов устраняют постоянное смещение часов, но не различие их частот. `direction` относится к SIP-диалогу: распределения двух направлений RTP объединяются, поэтому отдельно оценить асимметрию по этой гистограмме нельзя.

`sip_exporter_rtp_mos_score{carrier,ua_type,codec,source_country,direction,media_leg}` *(histogram, бакеты 1.0..5.0)*: MOS-LQ, оценённый по ITU-T G.107 E-model с предположением jitter-буфера 60 мс.

`sip_exporter_rtp_mos_f1{carrier,ua_type,codec,source_country,direction}` *(histogram, бакеты 1.0..5.0)*: MOS-LQ со строгим jitter-буфером (50 мс) — моделирует низколатентные эндпоинты с меньшей толерантностью к jitter.

`sip_exporter_rtp_mos_f2{carrier,ua_type,codec,source_country,direction}` *(histogram, бакеты 1.0..5.0)*: MOS-LQ с щедрым jitter-буфером (200 мс) — моделирует управляемые эндпоинты с глубокими буферами.

`sip_exporter_rtp_mos_adaptive{carrier,ua_type,codec,source_country,direction}` *(histogram, бакеты 1.0..5.0)*: MOS-LQ с адаптивным jitter-буфером (500 мс) — моделирует адаптивные эндпоинты, поглощающие значительный jitter.

`sip_exporter_rtp_r_factor{carrier,ua_type,codec,source_country,direction}` *(histogram, бакеты 10..100)*: E-model R-factor (ITU-T G.107), диапазон 0–100. Базовая оценка качества до преобразования R→MOS.

`sip_exporter_rtp_burst_loss_density{carrier,ua_type,codec,source_country,direction}` *(histogram, бакеты 10..100)*: доля потерянных пакетов, пришедшихся на burst-серии (≥ 3 последовательных потерь), диапазон 0–100.

`sip_exporter_rtp_gap_loss_density{carrier,ua_type,codec,source_country,direction}` *(histogram, бакеты 10..100)*: доля потерянных пакетов, пришедшихся на изолированные gap (< 3 последовательных потерь), диапазон 0–100.

`sip_exporter_rtp_active_streams{carrier,ua_type,codec,source_country,direction}` *(gauge)*: количество активных RTP-потоков. Сэмплируется раз в секунду; простаивающие потоки истекают через 30 с.

`sip_exporter_rtp_endpoint_mismatch_total{carrier,direction,type}` *(counter)*: source-port alias,
обученные для symmetric RTP. `type` пока всегда равен `source_port`; счётчик увеличивается один раз
для каждого успешно обученного alias и никогда не добавляет наблюдаемые IP-адрес или port в labels.

`sip_exporter_rtp_alias_active{carrier,direction}` *(gauge)*: число активных обученных source-port alias.
Значение увеличивается при обучении alias и уменьшается при замене media revision, завершении
вызова или истечении диалога.

**Как интерпретировать RTP MOS и R-factor**

Экспортёр оценивает качество звука раз в секунду для каждого потока. К наблюдаемой доле потерь
он прибавляет оценку доли пакетов, отброшенных джиттер-буфером. Пока джиттер не превышает
принятый размер буфера, эта добавка равна нулю. При превышении модель использует относительную
величину превышения, но не более 50%. Суммарную долю экспортёр ограничивает диапазоном 0–1
и переводит в проценты (`Ppl`).

Упрощённая модель предполагает случайные потери (`BurstR = 1`). По формуле 7-29 из
[ITU-T G.107 (06/2015)](https://www.itu.int/rec/T-REC-G.107-201506-I/en) экспортёр вычисляет
`Ie_eff = Ie + (95 - Ie) × Ppl / (Ppl + Bpl)`. Он ограничивает `R = 93.2 - Ie_eff` диапазоном
0–100, а MOS по формуле B-4 — диапазоном 1,0–4,5. При потерях выше 20% результат представляет
собой экстраполяцию. Отдельные метрики burst/gap относят серии из трёх и более потерь подряд
к burst, более короткие — к gap. Эти счётчики не влияют на `BurstR`.

Экспортёр использует фиксированные оценки влияния кодека (`Ie`) и устойчивости к потерям (`Bpl`).
В таблице I.4 [ITU-T G.113](https://www.itu.int/rec/T-REC-G.113/en) параметры зависят от размера
пакетов и способа компенсации потерь на приёмнике (PLC). По заголовкам RTP пассивный сенсор
не может определить способ компенсации.

Метка `codec` сохраняет имя из SDP `a=rtpmap`, даже если для него нет профиля MOS.
В этом случае экспортёр использует коэффициенты из строки «Прочие». Если в SDP нет
сопоставления, экспортёр использует статическое имя RTP, если оно известно. Для остальных
типов полезной нагрузки, включая динамические PT (96–127) без `a=rtpmap`, он указывает
`codec="other"`. При выборе профиля регистр букв не учитывается.

| Кодек | Ie | Bpl |
|---|---:|---:|
| PCMU, PCMA, G.722, G722, opus | 0 | 10 |
| G.726-32, G726-32 | 7 | 19 |
| G.723, G723, G.723.1, G723.1 | 15 | 19 |
| G.728, G728, G.729, G729 | 11 | 19 |
| Прочие | 10 | 10 |

> **При обновлении с 1.11.3** исправленный расчёт потерь может снизить все четыре оценки RTP MOS
> и R-factor. При PCMU, потерях 5% и нулевом джиттере MOS снижается с 4,30 до 3,18. Это ниже
> порога 3,5 из примера алерта `RTPMOSLow`. Исправленный выбор профиля для таких имён из SDP,
> как `G729` и `pcmu`, также может изменить MOS и R-factor даже при прежнем качестве сети.
> Учитывайте время обновления при сравнении с историей и разборе новых алертов.
> Оценки качества из отчётов эндпоинтов остаются прежними.

> **Ограничение корреляции:** Сначала RTP сопоставляется с SDP endpoint по destination,
> затем используется source fallback. Пакет, скоррелированный по destination, может обучить один
> source-port alias для своего SDP peer, только если source IP совпадает с этим peer и ownership
> однозначен. Это поддерживает symmetric RTP/NAT source-port remapping, но никогда не обучает смену
> source IP, ICE/TURN endpoint change или произвольный UDP-трафик. Learned alias ограничены media
> revision диалога и удаляются при re-INVITE replacement, BYE или expiry; отклонённый alias не влияет
> на SIP-метрики.

### Метрики качества RTP-диалога

Эти счётчики вычисляются при завершении диалога (BYE 200 OK или истечение Session-Expires) и несут только `carrier, ua_type, source_country, direction` (без лейбла `codec` — они описывают диалог, а не отдельный поток).

`sip_exporter_rtp_oneway_calls_total{carrier,ua_type,source_country,direction}` *(counter)*: завершённые диалоги с неожиданной односторонней передачей RTP в последней медиаревизии.

Если с каждой стороны для захвата доступна одна активная аудиосекция и их номера `m=` совпадают,
экспортёр сопоставляет предложение INVITE и ответ 200 OK ([RFC 3264 §6.1](https://www.rfc-editor.org/rfc/rfc3264#section-6.1)).
Атрибут медиасекции имеет приоритет над сессионным. По умолчанию действует `sendrecv`.
Пара `sendonly`/`recvonly` в любом порядке или односторонний ответ на `sendrecv`
разрешает RTP в согласованную сторону. Если виден только обратный RTP, счётчик растёт.
При двустороннем режиме или если по доступным эндпоинтам нельзя однозначно определить пару
и её направление, счётчик растёт, когда из двух и более зарегистрированных эндпоинтов
RTP наблюдался ровно на одном. Это правило применяется, если хотя бы один эндпоинт
остаётся общим при завершении диалога или экспортёр видел RTP этого диалога, пока
эндпоинт был общим. При общем адресе назначения исходный диалог можно определить по потоку
или уникальному источнику, включая изученный alias. Для него правило действует и после
завершения пересечения. Временное пересечение без RTP сохраняет согласованное направление.
Метка `direction` по-прежнему описывает SIP-вызов.

`sip_exporter_sessions_missing_rtp_total{carrier,ua_type,source_country,direction}` *(counter)*: диалоги с активными SDP-эндпоинтами на момент завершения и без RTP за всё время вызова.
Успешное пересогласование SDP через re-INVITE заменяет медиаревизию. Экспортёр исключает оба
эндпоинта каждой неактивной или отклонённой аудиосекции. Если активных эндпоинтов
не осталось, оба счётчика остаются без изменений. После возобновления
аудио ранее принятый RTP по-прежнему исключает событие Missing RTP.

> Обе метрики опираются на персистентную запись RTP по диалогу, переживающую
> истечение TTL потока, обеспечивая точную детекцию даже когда RTP-потоки
> были очищены до завершения диалога.

## Метрики RTCP (endpoint-reported)

Метрики RTCP строятся из RTCP Sender/Receiver Report (RFC 3550 §6), захватываемых eBPF-фильтром и коррелируемых с RTP-потоками по SSRC. Они отражают **RTP-статистику приёмника** для этого потока и дополняют пассивные RTP-метрики из точки захвата. Это не субъективная оценка качества звонка; метрики существуют только когда endpoint, SBC или миксер отправляет видимые сенсору SR/RR, поэтому нельзя предполагать их наличие в каждом развёртывании.

> **Захват:** RTCP разделяет V=2 и (при rtcp-mux, RFC 5761) порт с RTP; eBPF-фильтр различает их по 8-битному байту packet-type (200–204 для RTCP) и пропускает **полный** RTCP compound в userspace (RTP остаётся с 64-байтным header-only snapshot). rtcp-mux работает без доп. настройки. Non-mux RTCP на отдельном порту захватывается, если SDP объявила его через `a=rtcp` (RFC 3605) — учитываются и порт, и опциональный unicast-адрес (`a=rtcp:<port> IN IP4 <addr>`, RTCP на хосте, отличном от `c=`, только IPv4); при отсутствии и `a=rtcp-mux`, и `a=rtcp` legacy-RTCP на `port+1` (RFC 3550 §9) регистрируется автоматически.

Все метрики качества наследуют лейблы correlated-потока: `carrier, ua_type, codec, source_country, direction` (как у RTP-tier — `direction` = `inbound`/`outbound`). Блок RTCP-репорта, чей SSRC не совпал с трекаемым RTP-потоком, дропается (как и RTP без диалога).

`{carrier="...",ua_type="...",codec="...",source_country="...",direction="..."}`

`sip_exporter_rtcp_jitter_milliseconds{carrier,ua_type,codec,source_country,direction}` *(histogram, бакеты 0.1..500 мс)*: interarrival jitter, отрепорченный приёмником (блок RR), конвертированный из timestamp-единиц RTP в миллисекунды через clock rate потока.

`sip_exporter_rtcp_loss_fraction_percent{carrier,ua_type,codec,source_country,direction}` *(histogram, бакеты 0..100)*: доля потерянных RTP-пакетов с прошлого RR, в процентах (0–100). Поле RR — 8-битное отношение (N/256).

`sip_exporter_rtcp_cumulative_loss_total{carrier,ua_type,codec,source_country,direction}` *(counter)*: кумулятивная потеря пакетов, отрепорченная приёмником. Экспортёр дифференцирует последовательные репорты по SSRC: **первый** репорт для SSRC устанавливает baseline и не эмитит delta (поэтому счётчик отражает только потери с момента, когда экспортёр начал отслеживать поток, а не абсолютный кумулятивный итог эндпоинта), а сброс сессии или 24-битный wrap даёт текущее значение как delta. Счётчик монотонен и годится для `rate()`.

`sip_exporter_rtcp_rtt_milliseconds{carrier,ua_type,codec,source_country,direction}` *(histogram, бакеты 1..5000 мс)*: сетевой round-trip time, вычисленный из полей LSR/DLSR блока RR: `RTT = (now_NTP32 − LSR − DLSR) × 1000 / 65536` (RFC 3550 §6.4.1). Пропускается при `LSR=0` или `DLSR=0` (нет предшествующего SR), либо при отрицательном результате (clock skew). Требует примерно NTP-синхронизированных часов хоста.

`sip_exporter_rtcp_reports_total{carrier,ua_type,source_country,direction,type}` *(counter)*: количество блоков RTCP reception-report, обработанных для трекаемых потоков. `type` = `sr` (Sender Report, PT 200) или `rr` (Receiver Report, PT 201). Без лейбла `codec` (репорт описывает приём, а не кодек); считается на блок.

`sip_exporter_rtcp_orphan_reports_total` *(counter, без лейблов)*: блоки RTCP reception-report, чей SSRC не удалось сопоставить с трекаемым RTP-потоком (SSRC неизвестен, либо два потока коллизируют на SSRC и endpoint'ы репорта не совпадают ни с одним). Ненулевой `rate()` указывает на проблемы регистрации SDP/SSRC или на RTCP для звонков, которые экспортёр не отслеживает. Без лейблов — поток (и его carrier/codec-контекст) неизвестен.

> **RTT vs всё прочее:** у RTT нет эквивалента в пассивном RTP — одна точка сниффинга не может измерить end-to-end RTT только из RTP. RTT из RTCP — единственный источник сетевой задержки round-trip в sip-exporter. Используйте его для исследования маршрутизации, очередей и разговорной задержки; сам по себе он не диагностирует акустическое эхо.

> **Корреляция по SSRC:** блок репорта сопоставляется с RTP-потоком по его SSRC (destination-first, NAT-robust). При редкой коллизии SSRC (два потока переиспользуют SSRC в окне TTL) дезамбигуация по endpoint'ам; delta потери и лейблы всегда относятся к одному потоку.

## Системные метрики

`sip_exporter_system_error_total`: общее количество внутренних ошибок SIP Exporter. **Без лейблов `carrier` и `ua_type`.**

## Метрики самомониторинга

Метрики самомониторинга дают видимость внутреннего здоровья экспортёра. Все они **не имеют лейблов `carrier` и `ua_type`** — они измеряют сам экспортёр, а не SIP-трафик.

| Метрика | Тип | Описание |
|---------|-----|----------|
| `sip_exporter_socket_packets_received_total{iface}` | CounterVec | Всего пакетов, полученных от kernel AF_PACKET-сокета, по интерфейсам |
| `sip_exporter_socket_packets_dropped_total{iface}` | CounterVec | Всего пакетов, отброшенных ядром из-за переполнения receive-буфера сокета, по интерфейсам |
| `sip_exporter_rtp_dropped_total` | Counter | Всего RTP-пакетов, отклонённых admission-механизмом userspace packet-batch из-за недостаточной ёмкости или приоритета уже ожидающего SIP-батча |
| `sip_exporter_rtp_kernel_timestamp_missing_total` | Counter | RTP-пакеты, у которых отсутствовал kernel packet-ring timestamp и PDV деградировал до времени обработки (растущий rate означает ненадёжные PDV-замеры) |
| `sip_exporter_channel_length` | Gauge | Текущее количество пакетов во внутреннем буфере канала сообщений |
| `sip_exporter_channel_capacity` | Gauge | Ёмкость внутреннего буфера канала сообщений (константа: 10000) |
| `sip_exporter_parse_errors_total{type="..."}` | CounterVec | Всего ошибок разбора пакетов по типам |
| `sip_exporter_active_trackers{type="..."}` | GaugeVec | Текущее количество записей в картах трекеров |
| `sip_exporter_active_dialogs` | Gauge | Текущее количество активных SIP-диалогов |
| `sip_exporter_build_info{version="..."}` | GaugeFunc | Информация о сборке; константный лейбл `version`, значение всегда `1`. Полезен для инвентарных запросов `count by (version) (sip_exporter_build_info)` |

### Статистика AF_PACKET-сокета

`sip_exporter_socket_packets_received_total` и `sip_exporter_socket_packets_dropped_total` читаются из kernel `PACKET_STATISTICS` через `getsockopt()` каждую секунду. Ядро сбрасывает счётчики после каждого чтения, поэтому значения накапливаются в экспортёре. Обе метрики несут лейбл `iface` с именем сетевого интерфейса.

**Примеры PromQL:**
```promql
# Rate отброса пакетов на интерфейсе (пакетов/с)
rate(sip_exporter_socket_packets_dropped_total{iface="ens3"}[5m])

# Доля отброса по всем интерфейсам (процент от полученных)
sum(rate(sip_exporter_socket_packets_dropped_total[5m]))
  / sum(rate(sip_exporter_socket_packets_received_total[5m])) * 100

# Полученные пакеты по интерфейсам
sum by (iface) (rate(sip_exporter_socket_packets_received_total[5m]))
```

### Ошибки разбора

`sip_exporter_parse_errors_total{type="..."}` считает ошибки разбора по уровням протокола:

| Тип | Уровень | Описание |
|-----|---------|----------|
| `l2` | Ethernet | Пакет слишком короткий для Ethernet/VLAN-заголовка |
| `l3` | IPv4 | Не IPv4-пакет или IP-заголовок слишком короткий |
| `l4` | UDP | Не UDP-пакет или UDP-заголовок слишком короткий |
| `sip` | SIP | Нет SIP-payload, пакет слишком мал или нераспознанный метод |
| `vq` | Voice Quality | Не удалось разобрать тело VQ-отчёта RFC 6035 |
| `rtcp` | RTCP | Битый/усечённый RTCP-compound; валидный SR/RR-префикс до ошибки всё равно salvaged |

**Примеры PromQL:**
```promql
# Rate ошибок разбора по типам
sum by (type) (rate(sip_exporter_parse_errors_total[5m]))

# Всего ошибок разбора
sum(rate(sip_exporter_parse_errors_total[5m]))
```

### Буфер канала

`sip_exporter_channel_length` — периодически обновляемый мгновенный снимок текущей занятости внутреннего канала между читателем сокета и парсером. Gauge может не отразить краткий всплеск admission и оставаться ниже `channel_capacity` (10000), даже когда растёт `sip_exporter_rtp_dropped_total`. Положительный rate RTP drops — достоверный признак потерь в userspace; длительный backpressure способен также привести к потерям в kernel socket. Интерпретируйте userspace- и kernel-счётчики потерь отдельно.

**Примеры PromQL:**
```promql
# Утилизация канала (процент)
sip_exporter_channel_length / sip_exporter_channel_capacity * 100

# Алерт: канал переполняется
sip_exporter_channel_length / sip_exporter_channel_capacity > 0.8
```

### Активные трекеры

`sip_exporter_active_trackers{type="register|invite|options|bye|fas|rtp"}` показывает количество записей в каждой карте трекеров. Трекеры `register`/`invite`/`options`/`bye` хранят временные метки для измерения round-trip задержек (RRD, TTR, ORD, LRD, PBD) и очищаются через 60 секунд. Трекер `fas` содержит ответившие вызовы, ожидающие answer-side media или FAS-проверку. Трекер `rtp` содержит активные RTP-медиапотоки (коррелированные с SIP-диалогами) и истекает простаивающие потоки через 30 секунд.

**Примеры PromQL:**
```promql
# Активные трекеры по типам
sip_exporter_active_trackers

# Высокий INVITE-трекер указывает на множество ожидающих вызовов
sip_exporter_active_trackers{type="invite"}
```

### Активные диалоги

`sip_exporter_active_dialogs` показывает общее количество активных SIP-диалогов (то же значение, что `sum(sip_exporter_sessions)`, но без кардинальности лейблов). Полезно для быстрых проверок здоровья.

**Примеры PromQL:**
```promql
# Текущие активные диалоги
sip_exporter_active_dialogs

# Алерт: слишком много активных диалогов
sip_exporter_active_dialogs > 10000
```

## Метрики производительности RFC 6076

Все метрики RFC 6076 **разбиты по carrier, ua_type, source_country и direction** — каждый ratio/histogram вычисляется независимо для каждой комбинации лейблов. Это позволяет сравнивать SER, SEER, ISA, SCR, ASR, NER между операторами, типами устройств, странами источника и направлениями трафика в одном Prometheus-запросе.

Для существующего набора лейблов cumulative ratio gauges эмитят `0`, когда знаменатель равен нулю. Если трафик ещё не создал такой набор лейблов, time series отсутствует. Ограничивайте ratio-алерты совпадающим INVITE-трафиком, чтобы не трактовать ноль как активный сбой во время простоя.

**Пример:**
```promql
# SER по операторам
sip_exporter_ser

# Сравнение SER между операторами для конкретного типа устройств
sip_exporter_ser{ua_type="yealink"}

# Сравнение SER между операторами
# example: compare-carriers
sip_exporter_ser{carrier="carrier-a"} - ignoring (carrier) sip_exporter_ser{carrier="carrier-b"}
```

Метрики определены в [RFC 6076](https://datatracker.ietf.org/doc/html/rfc6076):

### Жизненный цикл диалога

```
INVITE → 200 OK → Диалог создан
                      │
                      ├──→ BYE → 200 OK → Диалог удален → SCR +1, SPD обновлён
                      │
                      └──→ [таймаут Session-Expires] → Диалог истёк → SCR +1, SPD обновлён
```

Диалоги отслеживаются с Session-Expires (RFC 4028). Если BYE не получен до таймаута, диалог очищается и засчитывается как «завершённый» в SCR.

| Метрика | Раздел RFC 6076 | Описание |
|---------|-----------------|----------|
| SER | §4.6 | Session Establishment Ratio |
| SEER | §4.7 | Session Establishment Effectiveness Ratio |
| ISA | §4.8 | Ineffective Session Attempts |
| SCR | §4.9 | Session Completion Ratio |
| RRD | §4.1 | Registration Request Delay |
| SPD | §4.5 | Session Process Duration |
| TTR | — | Time to First Response |
| PDD | — | Post Dial Delay |
| ASR | — | Answer Seizure Ratio (ITU-T E.411) |
| SDC | — | Session Duration Counter |
| NER | — | Network Effectiveness Ratio (GSMA IR.42) |
| ISS | — | Ineffective Session Severity |
| ORD | — | OPTIONS Response Delay |
| LRD | — | Location Registration Delay |

---

### Session Establishment Ratio (SER)

`sip_exporter_ser{carrier="...",ua_type="..."}`: процент успешно установленных сессий относительно общего числа попыток INVITE.

**Формула (RFC 6076 §4.6):**
```
SER = (INVITE → 200 OK) / (Всего INVITE - INVITE → 3xx) × 100
```

- **Re-INVITE исключены** из числителя и знаменателя — это не новые попытки сессии, они учитываются отдельно в `reinvite_total`
- Ответы 3xx (редиректы) **исключаются из знаменателя** — они не являются ни успехом, ни неудачей, а инструкцией маршрутизации
- Сессия считается установленной только когда инициирующий UA получает `200 OK` на свой INVITE
- Эмитит `0` для существующего набора лейблов, если INVITE-запросов не было
- Эмитит `0`, если все INVITE получили 3xx-ответы (знаменатель = 0)

**Важно:** SER — кумулятивная метрика, вычисляемая за всё время работы.

---

### Session Establishment Effectiveness Ratio (SEER)

`sip_exporter_seer{carrier="...",ua_type="..."}`: процент «эффективных» ответов на INVITE относительно общего числа нередиректных попыток INVITE.

**Формула (RFC 6076 §4.7):**
```
SEER = (INVITE → 200, 480, 486, 600, 603) / (Всего INVITE - INVITE → 3xx) × 100
```

- Ответы 3xx (редиректы) **исключаются из знаменателя** — как в SER
- Числитель включает ответы, представляющие ясный исход для конечного пользователя:
  - `200 OK` — сессия установлена
  - `480 Temporarily Unavailable` — пользователь временно недоступен
  - `486 Busy Here` — пользователь занят
  - `600 Busy Everywhere` — пользователь занят везде
  - `603 Decline` — пользователь отклонил вызов
- Ответы типа `400`, `404`, `500`, `503` **не** считаются эффективными — они указывают на инфраструктурные проблемы или проблемы маршрутизации
- Эмитит `0` для существующего набора лейблов, если INVITE-запросов не было
- Эмитит `0`, если все INVITE получили 3xx-ответы (знаменатель = 0)

**Важно:** Как и SER, SEER кумулятивна.

**Связь между SER и SEER:** SEER всегда >= SER, поскольку числитель SEER включает все ответы, засчитываемые в SER, плюс дополнительные «эффективные» коды ошибок (480, 486, 600, 603). Разрыв между ними показывает долю вызовов, получивших окончательный пользовательский исход, а не просто установление сессии.

**Примеры значений:**
- `100` — все нередиректные INVITE получили ясный исход (успех или явный отказ)
- `0` — все нередиректные INVITE получили инфраструктурные ошибки
- `0` — для существующего набора лейблов нет INVITE, все они были 3xx-редиректами либо все нередиректные INVITE получили инфраструктурные ошибки

---

### Ineffective Session Attempts (ISA)

`sip_exporter_isa{carrier="...",ua_type="..."}`: процент INVITE-запросов, приведших к серверным ошибкам или таймаутам.

**Формула (RFC 6076 §4.8):**
```
ISA % = (INVITE → 408, 500, 503, 504) / Всего INVITE × 100
```

- В отличие от SER/SEER, ответы 3xx **НЕ исключаются из знаменателя** — ISA измеряет надёжность инфраструктуры
- Числитель включает серверные ошибки, указывающие на перегрузку или неисправность системы:
  - `408 Request Timeout` — downstream-сервер не ответил
  - `500 Server Internal Error` — внутренний сбой сервера
  - `503 Service Unavailable` — сервис временно недоступен (перегрузка)
  - `504 Server Time-out` — шлюзный таймаут сервера
- Ответы типа `400`, `401`, `403`, `404` **не** учитываются — они указывают на клиентские проблемы, а не на серверные сбои
- Эмитит `0` для существующего набора лейблов, если INVITE-запросов не было

**Важно:** ISA кумулятивна за всё время работы.

**Связь с SER/SEER:** ISA измеряет здоровье инфраструктуры, тогда как SER/SEER — успех установления сессий. Растущий ISA обычно указывает на перегруженные или выходящие из строя downstream-серверы. В отличие от SER (который исключает 3xx), ISA включает все INVITE в знаменателе.

**Примеры значений:**
- `0` — серверных ошибок или таймаутов не обнаружено
- `5` — 5% INVITE привели к серверным сбоям (порог мониторинга)
- `>15` — серьёзные инфраструктурные проблемы, требующие немедленного внимания

#### Понимание ISA

ISA измеряет здоровье инфраструктуры, а не пользовательский опыт. В отличие от SER/SEER, которые измеряют успех установления сессий, ISA отслеживает серверные сбои, указывающие на системные проблемы.

| Тренд ISA | Что означает | Вероятные причины |
|-----------|--------------|-------------------|
| **ISA растёт** | Инфраструктура деградирует | Перегрузка серверов, потери пакетов в сети, отказ зависимостей (БД, кэш), некорректные балансировщики |
| **ISA падает** | Инфраструктура стабилизируется | Серверы восстанавливаются, ошибки уменьшаются, система возвращается к здоровому состоянию |
| **ISA 0–5%** | Здоровая система | Нормальная работа, действий не требуется |
| **ISA 5–15%** | Зона предупреждения | Разберитесь с возникающими проблемами до их эскалации |
| **ISA >15%** | Критично | Требуется немедленная диагностика — серверы или сеть отказывают |

---

### Session Completion Ratio (SCR)

`sip_exporter_scr{carrier="...",ua_type="..."}`: процент INVITE-сессий, полностью завершённых (установлены и терминированы), относительно общего числа попыток INVITE.

**Формула (RFC 6076 §4.9):**
```
SCR = (Завершённые сессии) / Всего INVITE × 100
```

- В отличие от SER/SEER, ответы 3xx **НЕ исключаются из знаменателя** — SCR измеряет сквозное завершение сессий
- Сессия считается «завершённой», когда:
  1. Получен `200 OK` на `BYE` (нормальное завершение), **ИЛИ**
  2. Диалог истёк по Session-Expires таймауту (RFC 4028)
- Истёкшие диалоги засчитываются как завершённые для предотвращения инфляции SCR от «зависших» сессий
- Session-Expires по умолчанию: 1800 секунд (30 минут), настраивается через SIP-заголовок `Session-Expires`
- Эмитит `0` для существующего набора лейблов, если INVITE-запросов не было

**Важно:** SCR кумулятивен за всё время работы.

**Связь с SER:** SCR всегда <= SER, поскольку только часть установленных сессий полностью завершается. Разрыв указывает на сессии, ещё активные или брошенные без BYE.

**Примеры значений:**
- `100` — все INVITE привели к полностью завершённым сессиям (INVITE→200 OK + BYE→200 OK)
- `50` — половина всех INVITE привела к полному циклу вызова
- `0` — ни одна сессия не была полностью завершена (либо нет ответов, либо нет BYE)

---

### Registration Request Delay (RRD)

`sip_exporter_rrd{carrier="...",ua_type="..."}`: гистограмма задержек в миллисекундах между отправкой REGISTER-запроса и получением ответа 200 OK.

**Формула (RFC 6076 §4.1):**
```
RRD = Время ответа 200 OK - Время REGISTER-запроса
```

- Измеряет round-trip время для SIP-транзакций регистрации
- Измеряются только успешные регистрации (ответы 200 OK)
- Экспонируется как Prometheus Histogram с бакетами: `[1, 5, 10, 25, 50, 100, 250, 500, 1000, 5000]` мс
- Используйте `histogram_quantile()` для алертов на основе перцентилей

**Примеры PromQL:**
```promql
# 95-й перцентиль задержки регистрации (все операторы)
histogram_quantile(0.95, sum(rate(sip_exporter_rrd_bucket[5m])) by (le))

# 95-й перцентиль задержки регистрации (конкретный оператор и тип устройств)
histogram_quantile(0.95, sum(rate(sip_exporter_rrd_bucket{carrier="carrier-a",ua_type="yealink"}[5m])) by (le))

# Средняя задержка регистрации
rate(sip_exporter_rrd_sum[5m]) / rate(sip_exporter_rrd_count[5m])
```

**Важно:** RRD измеряет задержку регистрации, а не задержку установления вызова. Используйте SER/SEER для метрик установления вызовов.

**Примеры значений:**
- `< 100 мс` — отличная производительность регистрации (локальная сеть)
- `100–500 мс` — приемлемая производительность (типичная WAN)
- `> 1000 мс` — потенциальные проблемы (перегрузка сети, перегрузка сервера)

**Примечание:** Используйте `histogram_quantile()` или `rate(sum)/rate(count)` для средних — гистограмма даёт полное распределение, а не только среднее.

---

### Session Process Duration (SPD)

`sip_exporter_spd{carrier="...",ua_type="..."}`: гистограмма длительностей завершённых SIP-сессий в секундах.

**Формула (RFC 6076 §4.5):**
```
SPD = Время окончания сессии - Время начала сессии (200 OK на INVITE)
```

- Измеряет время от установления сессии (`200 OK` на `INVITE`) до завершения сессии (`200 OK` на `BYE` или Session-Expires таймаут)
- Сессия начинается при создании диалога после получения `200 OK` на `INVITE`
- Сессия заканчивается, когда:
  1. Получен `200 OK` на `BYE` (нормальное завершение), **ИЛИ**
  2. Диалог истёк по Session-Expires (RFC 4028)
- Экспонируется как Prometheus Histogram с бакетами: `[1, 5, 10, 30, 60, 300, 600, 1800, 3600]` секунд
- Используйте `histogram_quantile()` для алертов на основе перцентилей

**Примеры PromQL:**
```promql
# 99-й перцентиль длительности сессии (все операторы)
histogram_quantile(0.99, sum(rate(sip_exporter_spd_bucket[5m])) by (le))

# 99-й перцентиль длительности сессии (конкретный оператор и тип устройств)
histogram_quantile(0.99, sum(rate(sip_exporter_spd_bucket{carrier="carrier-a",ua_type="yealink"}[5m])) by (le))

# Средняя длительность сессии
rate(sip_exporter_spd_sum[5m]) / rate(sip_exporter_spd_count[5m])
```

**Важно:** SPD измеряет фактическую длительность сессии, а не задержку установления. Используйте SER/SEER для метрик установления.

**Примеры значений:**
- `< 30 с` — короткие вызовы (IVR, голосовая почта)
- `180 с` — типичный голосовой вызов (~3 минуты)
- `> 3600 с` — длительные сессии (конференции, удержание вызова)

**Примечание:** Используйте `histogram_quantile()` или `rate(sum)/rate(count)` для средних — гистограмма даёт полное распределение, а не только среднее.

---

### Time to First Response (TTR)

`sip_exporter_ttr{carrier="...",ua_type="..."}`: гистограмма задержек в миллисекундах между INVITE-запросом и первым предварительным (1xx) ответом.

**Формула:**
```
TTR = Время первого 1xx-ответа - Время INVITE-запроса
```

- Не определён в RFC 6076, но является полезной операционной метрикой для детекции медленных SIP-серверов
- Измеряет время от INVITE до **первого** предварительного ответа (100 Trying, 180 Ringing, 183 Session Progress)
- Измеряется только первый 1xx-ответ — последующие предварительные ответы игнорируются
- Если предварительный ответ не получен (напр., INVITE → 200 OK напрямую), TTR не измеряется
- Экспонируется как Prometheus Histogram с бакетами: `[1, 5, 10, 25, 50, 100, 250, 500, 1000, 5000]` мс
- Используйте `histogram_quantile()` для алертов на основе перцентилей

**Примеры PromQL:**
```promql
# 95-й перцентиль времени до первого ответа (все операторы)
histogram_quantile(0.95, sum(rate(sip_exporter_ttr_bucket[5m])) by (le))

# 95-й перцентиль времени до первого ответа (конкретный оператор и тип устройств)
histogram_quantile(0.95, sum(rate(sip_exporter_ttr_bucket{carrier="carrier-a",ua_type="yealink"}[5m])) by (le))

# Среднее время до первого ответа
rate(sip_exporter_ttr_sum[5m]) / rate(sip_exporter_ttr_count[5m])
```

**Примеры значений:**
- `< 50 мс` — отличная отзывчивость сервера
- `100–500 мс` — приемлемо (типично для нагруженных серверов)
- `> 1000 мс` — потенциальные проблемы (перегрузка сервера, сетевая задержка)

---

### Post Dial Delay (PDD)

`sip_exporter_pdd{carrier="...",ua_type="..."}`: гистограмма задержек в миллисекундах между INVITE-запросом и ответом 180 Ringing.

**Формула:**
```
PDD = Время ответа 180 Ringing - Время INVITE-запроса
```

- Измеряет время от INVITE до ответа **180 Ringing** конкретно (не других 1xx-ответов)
- 100 Trying и 183 Session Progress **не** триггерят измерение PDD
- Если 180 Ringing не получен (напр., INVITE → 200 OK напрямую, или только 100 Trying), PDD не измеряется
- Экспонируется как Prometheus Histogram с бакетами: `[1, 5, 10, 25, 50, 100, 250, 500, 1000, 5000]` мс
- Используйте `histogram_quantile()` для алертов на основе перцентилей

**Примеры PromQL:**
```promql
# 95-й перцентиль Post Dial Delay (все операторы)
histogram_quantile(0.95, sum(rate(sip_exporter_pdd_bucket[5m])) by (le))

# 95-й перцентиль Post Dial Delay (конкретный оператор и тип устройств)
histogram_quantile(0.95, sum(rate(sip_exporter_pdd_bucket{carrier="carrier-a",ua_type="yealink"}[5m])) by (le))

# Средний Post Dial Delay
rate(sip_exporter_pdd_sum[5m]) / rate(sip_exporter_pdd_count[5m])
```

**Примеры значений:**
- `< 100 мс` — отлично (быстрое установление вызова)
- `100–500 мс` — приемлемо (типично для межоператорских вызовов)
- `> 3000 мс` — потенциальные проблемы (задержки маршрутизации, перегрузка сервера)

---

### Post Bye Delay (PBD)

`sip_exporter_pbd{carrier="...",ua_type="...",source_country="..."}` *(histogram, бакеты 1..5000 мс)*: задержка в миллисекундах между BYE-запросом и соответствующим ответом `200 OK BYE`. Измеряет, как быстро эндпоинт разрывает сессию после завершения вызова. Высокий PBD указывает на задержки обработки SBC/медиа-шлюза или конкуренцию за ресурсы.

**Бакеты:** 1, 5, 10, 25, 50, 100, 250, 500, 1000, 5000 мс.

**Примеры PromQL:**
```promql
# Средний PBD
rate(sip_exporter_pbd_sum[5m]) / rate(sip_exporter_pbd_count[5m])

# 95-й перцентиль
histogram_quantile(0.95, rate(sip_exporter_pbd_bucket[5m]))
```

---

### Answer Seizure Ratio (ASR)

`sip_exporter_asr{carrier="...",ua_type="..."}`: процент INVITE-запросов, получивших ответ 200 OK.

**Формула (ITU-T E.411):**
```
ASR = (INVITE → 200 OK) / Всего INVITE × 100
```

- Классическая телеком-метрика, определённая в ITU-T E.411; связана с (но отличается от) SER из RFC 6076 §4.6
- В отличие от SER, ответы 3xx **НЕ исключаются из знаменателя**
- Эмитит `0` для существующего набора лейблов, если INVITE-запросов не было

**Связь с SER:** ASR всегда <= SER. При наличии 3xx-ответов SER исключает их из знаменателя, делая SER выше. ASR держит все INVITE в знаменателе.

**Примеры PromQL:**
```promql
# Текущий ASR (по операторам)
sip_exporter_asr

# Сравнить с SER для детекции объёма редиректов
sip_exporter_ser - sip_exporter_asr
```

**Запросы по операторам:**
```promql
# ASR для конкретного оператора и типа устройств
sip_exporter_asr{carrier="carrier-a",ua_type="yealink"}

# Сравнение ASR по всем операторам
sip_exporter_asr
```

**Примеры значений:**
- `100` — все INVITE получили 200 OK
- `50` — половина INVITE получила 200 OK
- `0` — ни один INVITE не получил 200 OK

---

### Session Duration Counter (SDC)

`sip_exporter_sdc_total{carrier="...",ua_type="..."}`: общее количество завершённых SIP-сессий (Prometheus Counter).

- Считает сессии, завершённые через:
  1. `200 OK` на `BYE` (нормальное завершение), **ИЛИ**
  2. Диалог истёк по Session-Expires (RFC 4028)
- Те же события, что в числителе SCR, но экспонируется как Counter для rate-запросов

**Примеры PromQL:**
```promql
# Rate завершения сессий (сессий в секунду, по операторам)
rate(sip_exporter_sdc_total[5m])

# Rate завершения сессий для конкретного оператора и типа устройств
rate(sip_exporter_sdc_total{carrier="carrier-a",ua_type="yealink"}[5m])

# Rate завершения сессий в минуту
rate(sip_exporter_sdc_total[1m]) * 60
```

---

### Network Effectiveness Ratio (NER)

`sip_exporter_ner{carrier="...",ua_type="..."}`: процент INVITE-запросов, **не** приведших к неэффективным (инфраструктурным) ответам.

**Формула (GSMA IR.42):**
```
NER = (Всего INVITE - INVITE → 408, 500, 503, 504) / Всего INVITE × 100
NER = 100 - ISA
```

- Определён в GSMA IR.42 (не RFC 6076), широко используется в сетях мобильных операторов
- Ответы 3xx **НЕ исключаются из знаменателя**
- Измеряет качество сети включая завершение вызовов — более высокий NER означает меньше инфраструктурных сбоев
- Эмитит `0` для существующего набора лейблов, если INVITE-запросов не было

**Связь с ISA:** NER = 100 − ISA. Всегда используйте вместе: ISA для процента сбоев, NER для процента успеха.

**Примеры PromQL:**
```promql
# Текущий NER (по операторам)
sip_exporter_ner

# Проверка NER = 100 - ISA
sip_exporter_ner + sip_exporter_isa

# NER для конкретного оператора и типа устройств
sip_exporter_ner{carrier="carrier-a",ua_type="yealink"}
```

**Примеры значений:**
- `100` — нет инфраструктурных сбоев (все INVITE разрешились без 408/500/503/504)
- `95` — 5% INVITE попали в серверные ошибки или таймауты
- `0` — все INVITE привели к инфраструктурным сбоям

---

### Ineffective Session Severity (ISS)

`sip_exporter_iss_total{carrier="...",ua_type="..."}`: общее количество INVITE-запросов, приведших к неэффективным ответам (Prometheus Counter).

- Считает INVITE-ответы с кодами статуса: `408`, `500`, `503`, `504`
- Те же коды, что в числителе ISA, но экспонируется как абсолютный Counter
- Полезен для алертов на абсолютный объём инфраструктурных сбоев (в отличие от ISA, который — процент)

**Примеры PromQL:**
```promql
# Неэффективные сессии в секунду (по операторам)
rate(sip_exporter_iss_total[5m])

# Всего неэффективных сессий с момента старта
sip_exporter_iss_total

# Алерт: более 20 неэффективных сессий в секунду для любого оператора
rate(sip_exporter_iss_total[5m]) > 20
```

**Примеры значений:**
- `0` — инфраструктурных сбоев не обнаружено
- `rate > 5/с` — повышенный rate ошибок, требуется разбор
- `rate > 20/с` — критично, требуется немедленное внимание

---

### OPTIONS Response Delay (ORD)

`sip_exporter_ord{carrier="...",ua_type="..."}`: гистограмма задержек в миллисекундах между отправкой OPTIONS-запроса и получением любого ответа.

**Формула:**
```
ORD = Время ответа OPTIONS - Время OPTIONS-запроса
```

- Измеряет round-trip время для SIP OPTIONS-pong транзакций
- Измеряется любой ответ (не только 200 OK) — OPTIONS используется для keepalive/health-check
- OPTIONS-запросы отслеживаются по Call-ID с TTL-очисткой (60с)
- Экспонируется как Prometheus Histogram с бакетами: `[1, 5, 10, 25, 50, 100, 250, 500, 1000, 5000]` мс

**Примеры PromQL:**
```promql
# 95-й перцентиль задержки ответа OPTIONS (все операторы)
histogram_quantile(0.95, sum(rate(sip_exporter_ord_bucket[5m])) by (le))

# 95-й перцентиль задержки ответа OPTIONS (конкретный оператор и тип устройств)
histogram_quantile(0.95, sum(rate(sip_exporter_ord_bucket{carrier="carrier-a",ua_type="yealink"}[5m])) by (le))

# Средняя задержка ответа OPTIONS
rate(sip_exporter_ord_sum[5m]) / rate(sip_exporter_ord_count[5m])
```

**Примеры значений:**
- `< 50 мс` — отличная отзывчивость SIP-сервера
- `100–500 мс` — приемлемо (типично для WAN или нагруженных серверов)
- `> 1000 мс` — потенциальные проблемы (перегрузка сервера, сетевая задержка)

---

### Location Registration Delay (LRD)

`sip_exporter_lrd{carrier="...",ua_type="..."}`: гистограмма задержек в миллисекундах между отправкой REGISTER-запроса и получением 3xx-редиректа.

**Формула:**
```
LRD = Время ответа REGISTER 3xx - Время REGISTER-запроса
```

- Измеряет задержку для сценариев регистрационного редиректа (напр., SIP-балансировщик перенаправляет на другой регистратор)
- Измеряются только 3xx-ответы на REGISTER (200 OK измеряется в RRD)
- Использует тот же `registerTracker`, что и RRD — REGISTER→3xx триггерит LRD, REGISTER→200 OK триггерит RRD
- Экспонируется как Prometheus Histogram с бакетами: `[1, 5, 10, 25, 50, 100, 250, 500, 1000, 5000]` мс

**Примеры PromQL:**
```promql
# 95-й перцентиль задержки LRD (все операторы)
histogram_quantile(0.95, sum(rate(sip_exporter_lrd_bucket[5m])) by (le))

# 95-й перцентиль задержки LRD (конкретный оператор и тип устройств)
histogram_quantile(0.95, sum(rate(sip_exporter_lrd_bucket{carrier="carrier-a",ua_type="yealink"}[5m])) by (le))

# Средняя задержка LRD
rate(sip_exporter_lrd_sum[5m]) / rate(sip_exporter_lrd_count[5m])
```

**Примеры значений:**
- `< 50 мс` — быстрая обработка редиректа
- `100–500 мс` — приемлемо (редирект включает DNS или запрос к БД)
- `> 1000 мс` — потенциальные проблемы (медленный redirect-сервер, задержки DNS)

---

## Метрики качества голоса (RFC 6035)

Метрики качества голоса извлекаются из SIP PUBLISH- и NOTIFY-запросов, несущих тела `Content-Type: application/vq-rtcpxr` per RFC 6035 (RTCP XR SIP Package). Экспортёр разбирает блоки `VQSessionReport: CallTerm` и экспонирует каждое поле метрики как Prometheus Histogram с лейблами.

### Как это работает

**Источник данных:** SIP-эндпоинты (IP-телефоны, АТС, SBC, медиа-шлюзы) генерируют отчёты о качестве голоса после завершения каждого вызова. Эти отчёты содержат RTP-статистику, измеренную во время вызова — потери пакетов, jitter, задержка, MOS-оценки, R-factor. Отчёты отправляются как SIP PUBLISH или NOTIFY с `Content-Type: application/vq-rtcpxr` на эндпоинт-коллектор.

**Путь захвата:**
```
SIP-эндпоинт → PUBLISH/NOTIFY → Сеть → eBPF-захват → SIP-парсер → VQ-парсер → Prometheus histogram
```

Экспортёр **не** генерирует и не вычисляет метрики качества голоса самостоятельно. Он только разбирает и экспортирует значения, сообщённые SIP-эндпоинтами. Точность метрик полностью зависит от реализации RTP-статистики на отчётном эндпоинте.

**PUBLISH vs NOTIFY:**
- **PUBLISH** — эндпоинт отправляет VQ-отчёт на выделенный URI-коллектор (напр., `sip:collector@example.com`). Наиболее распространённый метод в enterprise- и carrier-средах.
- **NOTIFY** — эндпоинт отправляет VQ-отчёт через SIP event package subscription. Используется, когда коллектор подписан на `vq-rtcpxr`-события от эндпоинта.

Оба метода производят идентичные тела VQ-отчётов. Экспортёр обрабатывает их эквивалентно — единственное отличие — счётчик SIP-метода (`sip_exporter_publish_total` vs `sip_exporter_notify_total`).

### Детекция

Экспортёр детектирует VQ-отчёты, когда:
1. Получен SIP-запрос (обычно PUBLISH или NOTIFY, хотя проверка Content-Type не зависит от метода)
2. Заголовок `Content-Type` содержит `application/vq-rtcpxr`
3. Тело начинается с `VQSessionReport`

Если тело не удалось разобрать, экспортёр инкрементирует `sip_exporter_system_error_total` и `sip_exporter_parse_errors_total{type="vq"}`, и пропускает отчёт.

### Разрешение лейблов

Все VQ-метрики включают лейблы `carrier`, `ua_type`, `source_country` и `direction`, разрешённые из SIP PUBLISH/NOTIFY-пакета:

| Лейбл | Разрешение |
|-------|------------|
| `carrier` | Source IP PUBLISH/NOTIFY-запроса → CIDR-маппинг по `carriers.yaml` |
| `ua_type` | Заголовок `User-Agent` PUBLISH/NOTIFY-запроса → regex-маппинг по `user_agents.yaml` |
| `source_country` | Source IP → GeoIP/carrier.country (тот же приоритет, что у всех метрик) |
| `direction` | `inbound`/`outbound` по `pkttype` PUBLISH/NOTIFY-запроса (как у остальных метрик) |

В отличие от метрик установления вызова (INVITE/BYE), где carrier разрешается из INVITE и распространяется через трекеры, VQ-метрики используют carrier/ua_type из PUBLISH/NOTIFY-запроса напрямую. Это связано с тем, что VQ-отчёты отправляются **после** завершения вызова и могут приходить от устройства, отличного от инициатора вызова (напр., SBC, генерирующий отчёты для всех проксируемых вызовов).

### Что измеряет каждая метрика

13 VQ-метрик соответствуют полям блока `VQSessionReport` RFC 6035. Каждое поле сообщается SIP-эндпоинтом на основе его RTP-статистики:

| Категория | Метрики | Источник |
|-----------|---------|----------|
| **Потери пакетов** | NLR, JDR, BLD, GLD | Статистика потерь RTP-пакетов (RTCP XR blocks) |
| **Задержка** | RTD, ESD | Измерение round trip time + задержка обработки эндпоинта |
| **Jitter** | IAJ, MAJ | Вариация interarrival времени RTP-таймстампов |
| **MOS-оценки** | MOSLQ, MOSCQ | Оценивается эндпоинтом по ITU-T G.107 (E-Model) |
| **R-factor** | RLQ, RCQ | Выход ITU-T G.107 E-Model (шкала 0–120) |
| **Эхо** | RERL | Echo return loss после эхоподавления |

**Важно:** Не все эндпоинты сообщают все 13 метрик. Экспортёр наблюдает гистограммы только для полей, присутствующих в теле отчёта. Отсутствующие поля молча пропускаются (см. [Частичные отчёты](#частичные-отчёты) ниже).

### Voice Quality Reports Total

`sip_exporter_vq_reports_total{carrier="...",ua_type="..."}`: общее количество VQ-отчётов сессий, успешно обработанных (Prometheus Counter).

**Примеры PromQL:**
```promql
# Rate обработки VQ-отчётов
rate(sip_exporter_vq_reports_total[5m])

# VQ-отчёты по операторам
sip_exporter_vq_reports_total{carrier="carrier-a"}
```

### Network Loss Rate (NLR)

`sip_exporter_vq_nlr_percent{carrier="...",ua_type="..."}`: гистограмма процента потерь сетевых пакетов.

- Измеряет процент RTP-пакетов, потерянных в сети (не восстановленных jitter-буфером)
- Диапазон: 0–100%
- Бакеты: `[0, 0.1, 0.5, 1, 2, 5, 10, 20, 50, 100]`

**Примеры PromQL:**
```promql
# Средний NLR по операторам
rate(sip_exporter_vq_nlr_percent_sum[5m]) / rate(sip_exporter_vq_nlr_percent_count[5m])

# 95-й перцентиль потерь
histogram_quantile(0.95, sum(rate(sip_exporter_vq_nlr_percent_bucket[5m])) by (le))
```

### Jitter Buffer Discard Rate (JDR)

`sip_exporter_vq_jdr_percent{carrier="...",ua_type="..."}`: гистограмма процента отброса jitter-буфером.

- Измеряет процент RTP-пакетов, отброшенных jitter-буфером (слишком поздно или рано)
- Диапазон: 0–100%
- Бакеты: `[0, 0.1, 0.5, 1, 2, 5, 10, 20, 50, 100]`

### Burst Loss Density (BLD)

`sip_exporter_vq_bld_percent{carrier="...",ua_type="..."}`: гистограмма плотности burst-потерь в процентах.

- Измеряет плотность потерь пакетов в burst-периодах
- Диапазон: 0–100%
- Бакеты: `[0, 0.1, 0.5, 1, 2, 5, 10, 20, 50, 100]`

### Gap Loss Density (GLD)

`sip_exporter_vq_gld_percent{carrier="...",ua_type="..."}`: гистограмма плотности gap-потерь в процентах.

- Измеряет плотность потерь пакетов в gap-периодах (не burst)
- Диапазон: 0–100%
- Бакеты: `[0, 0.1, 0.5, 1, 2, 5, 10, 20, 50, 100]`

### Round Trip Delay (RTD)

`sip_exporter_vq_rtd_ms{carrier="...",ua_type="..."}`: гистограмма round trip delay в миллисекундах.

- Измеряет сетевое round trip время для RTP-потока
- Бакеты: `[1, 5, 10, 25, 50, 100, 250, 500, 1000, 5000]` мс

**Примеры PromQL:**
```promql
# 95-й перцентиль round trip delay
histogram_quantile(0.95, sum(rate(sip_exporter_vq_rtd_ms_bucket[5m])) by (le))
```

### End System Delay (ESD)

`sip_exporter_vq_esd_ms{carrier="...",ua_type="..."}`: гистограмма задержки эндпоинта в миллисекундах.

- Измеряет полную задержку, добавляемую эндпоинтом (jitter-буфер, кодек и т.д.)
- Бакеты: `[1, 5, 10, 25, 50, 100, 250, 500, 1000, 5000]` мс

### Interarrival Jitter (IAJ)

`sip_exporter_vq_iaj_ms{carrier="...",ua_type="..."}`: гистограмма interarrival jitter в миллисекундах.

- Измеряет статистическую вариацию interarrival времени RTP-пакетов
- Бакеты: `[0.1, 0.5, 1, 5, 10, 20, 50, 100, 200, 500]` мс

### Mean Absolute Jitter (MAJ)

`sip_exporter_vq_maj_ms{carrier="...",ua_type="..."}`: гистограмма среднего абсолютного jitter в миллисекундах.

- Измеряет среднее абсолютное значение jitter
- Бакеты: `[0.1, 0.5, 1, 5, 10, 20, 50, 100, 200, 500]` мс

### MOS Listening Quality (MOSLQ)

`sip_exporter_vq_mos_lq{carrier="...",ua_type="..."}`: гистограмма оценки MOS Listening Quality.

- Оценка MOS для одностороннего качества прослушивания (без учёта эха)
- Диапазон: 1.0–4.9
- Бакеты: `[1.0, 1.5, 2.0, 2.5, 3.0, 3.5, 4.0, 4.5, 5.0]`

**Примеры PromQL:**
```promql
# Средний MOS Listening Quality
rate(sip_exporter_vq_mos_lq_sum[5m]) / rate(sip_exporter_vq_mos_lq_count[5m])

# Доля отчётов о качестве с MOS <= 3.0, %
# example: low-mos-percent
sum(rate(sip_exporter_vq_mos_lq_bucket{le="3"}[5m]))
  / sum(rate(sip_exporter_vq_mos_lq_count[5m])) * 100
```

**Примеры значений:**
- `4.0–4.9` — отличное качество
- `3.5–4.0` — хорошее качество
- `3.0–3.5` — приемлемое качество
- `1.0–3.0` — плохое качество, требуется разбор

### MOS Conversational Quality (MOSCQ)

`sip_exporter_vq_mos_cq{carrier="...",ua_type="..."}`: гистограмма оценки MOS Conversational Quality.

- Оценка MOS, включающая оба направления и эффекты эха
- Диапазон: 1.0–4.9
- Бакеты: `[1.0, 1.5, 2.0, 2.5, 3.0, 3.5, 4.0, 4.5, 5.0]`

### R-factor Listening Quality (RLQ)

`sip_exporter_vq_rlq{carrier="...",ua_type="..."}`: гистограмма R-factor Listening Quality.

- R-factor для одностороннего качества прослушивания (ITU-T G.107)
- Диапазон: 0–120 (обычно 0–100)
- Бакеты: `[0, 10, 20, 30, 50, 60, 70, 80, 90, 100, 120]`

**Примеры значений:**
- `90–100` — отлично
- `80–90` — хорошо
- `70–80` — приемлемо
- `< 70` — плохо

### R-factor Conversational Quality (RCQ)

`sip_exporter_vq_rcq{carrier="...",ua_type="..."}`: гистограмма R-factor Conversational Quality.

- R-factor, включающий оба направления и эффекты эха
- Диапазон: 0–120
- Бакеты: `[0, 10, 20, 30, 50, 60, 70, 80, 90, 100, 120]`

### Residual Echo Return Loss (RERL)

`sip_exporter_vq_rerl_db{carrier="...",ua_type="..."}`: гистограмма residual echo return loss в дБ.

- Измеряет echo return loss после эхоподавления
- Более высокие значения означают меньше эха
- Бакеты: `[0, 5, 10, 15, 20, 30, 40, 50, 60, 80, 100]` дБ

### Частичные отчёты

Не все VQ-отчёты сессий содержат все 13 метрик. Экспортёр наблюдает гистограммы только для полей, присутствующих в теле отчёта. Отсутствующие поля молча пропускаются. Это означает, что значения `*_count` могут различаться между VQ-метриками.

### Формат VQ-отчёта

Ожидаемый формат тела (RFC 6035):
```
VQSessionReport: CallTerm
CallID: <call-id>
LocalID: <sip-uri>
RemoteID: <sip-uri>
NLR=0.50 JDR=1.20 BLD=0.30 GLD=0.10
RTD=45.5 ESD=20.3 IAJ=5.2 MAJ=3.1
MOSLQ=4.5 MOSCQ=4.2 RLQ=92.0 RCQ=88.0
RERL=55.0
```

Несколько метрик могут быть на одной строке (через пробел) или на отдельных строках. Строки заголовков (содержащие `:`, но не `=`) игнорируются.

---

## Алерты

Репозиторий включает преднастроенные правила алертов и дашборды для работы мониторинга из коробки.

### Что включено

| Компонент | Файл | Описание |
|-----------|------|----------|
| Дашборд Grafana | [`examples/grafana-dashboard.json`](../examples/grafana-dashboard.json) | Полный production-дашборд (переменные, все типы метрик) |
| Руководство по алертингу | [`docs/ALERTING.ru.md`](ALERTING.ru.md) | Полный справочник: правила, конфиги Alertmanager (Slack/PagerDuty/Email), настройка порогов |

### Сводка алертов по категориям

#### Детекция фрода

| Алерт | Метрика | Триггер | Severity |
|-------|---------|---------|----------|
| `SIPRegistrationScan` | `register_scan_total` | rate > 0 (один IP регистрирует много аккаунтов) | critical |
| `SIPInviteBurst` | `invite_burst_total` | rate > 0 (один IP флудит INVITE) | critical |
| `SIPRegistrationCountryChange` | `register_country_change_total` | increase > 0 или positive series впервые появилась за 5м | warning |
| `SIPSessionCapacityExhaustion` | `sessions_utilization` | > 90% в течение 5м | warning |

#### Здоровье SIP

| Алерт | Метрика | Триггер | Severity |
|-------|---------|---------|----------|
| `SIPExporterDown` | `up` | == 0 в течение 1м | critical |
| `SIPHighServerErrorRate` | `isa` | avg > 50% в течение 1м | critical |
| `SIPSessionEstablishmentCritical` | `ser` | < 20% в течение 2м | critical |
| `SIPSessionEstablishmentLow` | `ser` | < 50% в течение 5м | warning |
| `SIPRegistrationSlow` | `rrd` | p95 > 500мс в течение 5м | warning |
| `SIPPacketDropHigh` | `socket_packets_dropped_total` | > 10/с в течение 2м | warning |

#### Качество голоса (RTP)

| Алерт | Метрика | Триггер | Severity |
|-------|---------|---------|----------|
| `RTPMOSLow` | `rtp_mos_score` | avg < 3.5 в течение 5м | warning |
| `RTPPacketLossHigh` | `rtp_packets_lost_total` / `rtp_packets_total` | > 5% в течение 5м | warning |
| `RTPJitterHigh` | `rtp_jitter_milliseconds` | p95 > 50мс в течение 5м | warning |

### Рекомендации по порогам

| Метрика | Зелёная | Жёлтая | Красная |
|---------|---------|--------|---------|
| SER | ≥ 95% | 80–95% | < 80% |
| SEER | ≥ 95% | 80–95% | < 80% |
| ISA | < 5% | 5–15% | > 15% |
| SCR | ≥ 80% | 60–80% | < 60% |
| RRD p95 | < 100мс | 100–500мс | > 500мс |
| RTP MOS | ≥ 4.0 | 3.5–4.0 | < 3.5 |
| RTP Jitter p95 | < 30мс | 30–50мс | > 50мс |
| RTP Packet Loss | < 2% | 2–5% | > 5% |

Полное руководство по алертингу с правилами Prometheus, конфигами Alertmanager и лучшими практиками: [`docs/ALERTING.ru.md`](ALERTING.ru.md).
