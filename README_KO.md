# Usage Statistics — CLIProxyAPI 플러그인

[English](README.md) | **한국어**

`usage-statistics`는 CLIProxyAPI의 동적 라이브러리 플러그인입니다.
`logs/access.log`(JSON Lines)에서 토큰 사용량을 수집해 SQLite(`data/stats.db`)에
정규화 저장하고, Management Center에 **사용량 및 비용 (Usage & Cost)** 페이지와
`/v0/management/usage-statistics/` Management API를 제공합니다.

CLIProxyAPI나 Management Center의 소스 수정이 전혀 필요 없습니다.
메뉴는 플러그인 리소스 시스템을 통해 자동으로 표시되므로, CLIProxyAPI가
자동 다운로드하는 순정 `management.html`이 그대로 동작합니다 — 라우팅,
새로고침, 다크 모드, 단일 HTML 프로덕션 빌드 모두 수정 없는 Management
Center가 처리합니다.

## 주요 기능

- **증분 로그 수집** — 마지막 byte offset부터 이어 읽기, 로그 로테이션/
  truncate 탐지, 잘린 마지막 JSON 라인 보류 후 다음 실행에서 재처리,
  서버 재시작 후 이어서 처리
- **중복 방지** — 정규화 필드 + 파일 식별 정보 + byte offset 기반
  HMAC-SHA256 fingerprint (원본 로그 라인은 저장하지 않음)
- **비용 계산** — 모델별 USD/1M 토큰 가격 규칙(버전 관리), 정수 nano-USD
  연산으로 부동소수점 누적 오차 방지, 과거 이벤트 비용은 명시적 재계산
  요청 시에만 변경
- **USD/KRW 통화 전환** — 기준 비용은 USD 저장, KRW는 표시 단계 환산.
  환율은 관리자 수동 설정(외부 환율 API 호출 없음), 미설정 시 ₩0이 아닌
  **환율 미설정** 표시
- **보존 정책** — 상세 이벤트 기본 365일, 만료 전 일별 집계 생성,
  24시간에 1회만 정리 실행, 트랜잭션 기반 삭제
- **정직한 UI** — 로그에 없는 필드(Provider, latency, TTFT, 상태 코드 등)는
  0으로 위조하지 않고 미수집으로 안내, capabilities 응답 기반 화면 구성

## 아키텍처

계층 분리(향후 CLIProxyAPI 변경 영향 최소화):

| 계층 | 파일 | 역할 |
| --- | --- | --- |
| ABI 어댑터 | `abi.go` | C ABI 진입점 (cgo) |
| RPC 디스패치 | `plugin.go` | plugin.register / usage.handle / management.* |
| 설정 | `config.go` | YAML 파싱, 설치 루트 기준 경로 해석 |
| 로그 입력 어댑터 | `collector.go` | 증분 JSONL 수집, 로테이션/truncate 탐지 |
| 스키마 어댑터·정규화 | `schema.go` | 5필드 JSONL → 정규화 이벤트, HMAC fingerprint |
| 저장 계층 | `store.go` | SQLite (순수 Go `modernc.org/sqlite`, WAL, 마이그레이션) |
| 가격 계산 엔진 | `pricing.go` | 정수 nano-USD 연산 |
| 서비스 | `service.go` | 수명주기, 폴링 루프, 일일 보존 정리, usage.handle → access.log |
| Management API | `management.go` | summary / timeseries / models / events / pricing / exchange-rate / cleanup / health / capabilities |
| 관리자 UI | `page.go` | 내장 HTML 페이지 (USD/KRW 토글, 차트, 다크 모드) |

### 데이터 흐름

```
CLIProxyAPI 요청 → usage.handle(UsageRecord)
    → (write-access-log: true) 확정 5필드 JSONL을 logs/access.log에 추가
logs/access.log → collector (10초 폴링, 증분 offset)
    → 정규화 + HMAC fingerprint → SQLite data/stats.db
Management Center → 플러그인 메뉴 "Usage & Cost" (iframe)
    → /v0/management/usage-statistics/* (Bearer 관리 키)
```

수집 경로가 로그 파일 하나뿐이므로 `usage.handle` 기록과 다른 생산자가 쓴
기록이 이중 계상되지 않습니다. fingerprint가 재읽기를 중복 제거하면서도,
서로 다른 offset의 정상적인 동일 요청은 별개로 보존합니다.

확정된 로그 스키마는 정확히 다음과 같습니다:

```json
{"timestamp":"...","model":"...","prompt_tokens":0,"completion_tokens":0,"total_tokens":0}
```

## 빌드

Go 1.26+ 와 CGO(C 툴체인)가 필요합니다. 배포 서버에서는 CLIProxyAPI의
빌더 이미지와 동일한 환경을 쓰는 것이 가장 쉽습니다:

```bash
# CLIProxyAPI Dockerfile과 같은 golang:1.26-bookworm에서 linux .so 빌드
make docker-build
# 또는 네이티브 빌드:
make build            # dist/usage-statistics.{so|dylib|dll} 생성
make test             # 순수 Go 테스트, CGO 불필요
```

## 설치 (Docker Compose)

실측 컨테이너 정보(CLIProxyAPI main `f71ec0eb`, v7.2.95): WORKDIR은
`/CLIProxyAPI`(`/app` 아님), 단일 인스턴스, 기본 root 실행. 순정 compose
파일이 이미 `./logs:/CLIProxyAPI/logs`와 `./plugins:/CLIProxyAPI/plugins`를
마운트합니다.

1. 플러그인 바이너리를 호스트 plugins 디렉터리로 복사:

   ```bash
   cp dist/usage-statistics.so /path/to/CLIProxyAPI/plugins/usage-statistics.so
   ```

2. 영속 data 볼륨 추가 — `deploy/docker-compose.override.yml`을
   `docker-compose.yml` 옆에 복사:

   ```bash
   cp deploy/docker-compose.override.yml /path/to/CLIProxyAPI/
   ```

3. `deploy/config.snippet.yaml`을 `config.yaml`의 `plugins:` 섹션에 병합.

4. 재시작:

   ```bash
   docker compose up -d
   ```

5. Management Center를 엽니다. 사이드바에 **Usage & Cost** 메뉴가
   나타납니다(플러그인 리소스). 플러그인 iframe은 CPA 백엔드 origin에서
   서빙되어 Management Center의 프론트엔드 인증 저장소를 읽을 수 없으므로,
   페이지에서 CPA 관리 키를 입력받습니다. 키는 `sessionStorage`에만
   보관됩니다.

### 단일 writer

지원 토폴로지는 CLIProxyAPI 인스턴스 1개 + SQLite writer 1개입니다
(플러그인이 단일 CPA 프로세스 안에서 동작). 여러 replica가 같은
`data/stats.db`를 쓰면 안 됩니다. replica 구성이 필요하면 플러그인을
한 인스턴스로 제한하거나 다중 writer를 지원하는 외부 DB로 전환하세요.

## 설정

```yaml
plugins:
  enabled: true
  dir: plugins
  configs:
    usage-statistics:
      enabled: true
      priority: 1
      log-path: logs/access.log        # 설치 루트 기준 상대 경로
      database-path: data/stats.db
      retention-days: 365
      aggregate-retention-days: 0      # 0 = retention-days와 동일
      poll-interval-seconds: 10
      write-access-log: true           # usage.handle 레코드를 access.log에 기록
      max-token-value: 100000000
```

## Management API

모든 라우트는 표준 관리 인증 필요
(`Authorization: Bearer <key>` 또는 `X-Management-Key`):

```
GET  /v0/management/usage-statistics/capabilities
GET  /v0/management/usage-statistics/summary?from=&to=
GET  /v0/management/usage-statistics/timeseries?from=&to=&bucket=hour|day
GET  /v0/management/usage-statistics/models?from=&to=
GET  /v0/management/usage-statistics/events?from=&to=&model=&limit=&offset=
GET  /v0/management/usage-statistics/health
GET  /v0/management/usage-statistics/pricing
PUT  /v0/management/usage-statistics/pricing     {"model","inputPricePerMillion","outputPricePerMillion","recalculate":false}
GET  /v0/management/usage-statistics/exchange-rate
PUT  /v0/management/usage-statistics/exchange-rate  {"rate":1380,"sourceName":"..."}
POST /v0/management/usage-statistics/cleanup
```

리소스 페이지(메뉴): `GET /v0/resource/plugins/usage-statistics/usage`

## 가격·통화 의미론

- 비용은 **USD**로 계산·저장(`estimated_cost_usd`)하며, 이벤트별로 적용된
  `pricing_rule_id`/`pricing_rule_version`을 기록합니다.
- 모델 가격 변경은 새 규칙 버전을 만듭니다. 과거 이벤트의 비용은
  관리자가 명시적으로 재계산(`"recalculate": true`)하지 않는 한 유지됩니다.
- KRW는 수동 설정한 USD/KRW 환율로 표시 시점에 환산합니다. 환율 미설정
  시 UI는 ₩0이 아닌 **환율 미설정**을 표시합니다.
- 외부 환율 API는 호출하지 않습니다(설계상 수동).
- 내부 비용 연산은 정수 nano-USD를 사용해 부동소수점 누적 오차를
  방지합니다(테스트로 검증).

## 보존 정책

- 상세 이벤트: `retention-days` (기본 365)
- 일별 집계: `aggregate-retention-days` (0 = 상세와 동일)
- 정리 작업은 24시간에 최대 1회 실행(매시간·시작 시 확인). 만료되는
  상세 행을 `daily_usage_aggregates`로 집계한 뒤 한 트랜잭션에서
  삭제합니다. 보존 기간 설정 변경만으로는 즉시 삭제되지 않으며,
  예약/명시적 정리 실행에서만 삭제됩니다.

## 백업 / 복구 / 롤백

```bash
# 백업 (WAL 덕에 실행 중에도 가능하지만 일관성을 위해 정지 권장):
docker compose stop
cp data/stats.db data/stats.db.bak   # stats.db-wal/-shm이 있으면 함께
docker compose start

# 복구:
docker compose stop
cp data/stats.db.bak data/stats.db
rm -f data/stats.db-wal data/stats.db-shm
docker compose start

# 롤백 (플러그인 비활성화):
#   1. config.yaml에서 plugins.configs.usage-statistics.enabled: false 또는
#   2. plugins/usage-statistics.so 삭제
# 이후: docker compose restart
# 통계 DB와 로그는 그대로 유지됩니다.
```

## 업데이트

```bash
make docker-build
cp dist/usage-statistics.so /path/to/CLIProxyAPI/plugins/usage-statistics.so
docker compose restart
```

스키마 마이그레이션은 자동 실행됩니다(`schema_migrations` 테이블 참조).

## 서버 검증 체크리스트

```bash
docker compose build --no-cache   # CPA 이미지를 직접 빌드하는 경우에만
docker compose up -d
docker compose ps
docker compose logs --tail=200
```

1. CLIProxyAPI 정상 시작, 로그에 플러그인 등록 확인
2. Management Center 로그인 정상
3. "Usage & Cost" 메뉴 표시
4. 기존 `logs/access.log` 라인 수집 (`summary.events` > 0)
5. 새 요청이 증분 반영 (폴링 10초)
6. 호스트 볼륨에 `data/stats.db` 생성
7–8. `docker compose restart` / `down && up -d` 후 데이터 유지
9. 환율 설정 후 USD/KRW 토글 동작
10. 환율 미설정 시 "환율 미설정" 표시
11. `POST .../cleanup`이 365일 초과 fixture를 정리하고 집계 기록
12. 기존 관리자 기능 정상 (플러그인은 라우트 추가만 함)
13. `management.html`은 순정 자동 다운로드 자산 그대로 유지

## 라이선스

이 저장소의 라이선스 파일을 확인하세요.
