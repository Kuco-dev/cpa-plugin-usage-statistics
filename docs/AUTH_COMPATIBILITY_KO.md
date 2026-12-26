# CLIProxyAPI Usage Statistics 인증 호환성 작업 보고서

## 범위와 판정

작업 대상: `cpa-plugin-usage-statistics` (로컬 작업 트리).
기준 Git: `main`, `dff1519ebda20da4043e336c418f21020a74f2fe`. 시작 시 변경사항 없음.

사용자가 조사 중 **“플러그인만 수정: 저장된 로그인 재사용으로 제한”**을 선택했다.
따라서 구현은 같은 origin의 **기억된 Management Center 로그인**에 한정된다.
별도 키 입력 없이 자동 로딩되지만, 비밀번호 기억을 끈 메모리 전용 로그인까지
지원하는 완전한 SSO는 아니다. CLIProxyAPI 본체·Management Center 소스는 수정하지 않았다.
운영 배포·재시작·정리·설정 변경 및 commit/push를 수행하지 않았다.

## 1. 확인한 운영 환경과 원인

| 항목 | 확인 결과 |
|---|---|
| 운영 URL | `https://api.kuco.dev/management.html` |
| 운영 CPA | HTTP 응답 헤더 `v8.0.51`, commit `7cad1cb`, build `2026-11-01T17:08:30Z` |
| 플러그인 지원 | `X-CPA-SUPPORT-PLUGIN: 1` |
| 운영 리소스 | `/v0/resource/plugins/usage-statistics/usage`: HTTP 200, 기존 v1 전용 디코더 포함 |
| 무인증 통계 요청 | `/v0/management/usage-statistics/health`: HTTP 401, `missing management key` |
| 운영 CPAMC | 배포 JS가 공식 `v1.27.3`의 인라인 JS와 SHA-256 일치 |
| 운영 저장소 형식 | `cli-proxy-auth` 존재, 접두사 `enc::v2::` 확인; 자격증명 값은 출력하지 않음 |

CPAMC 저장소 변경 커밋 `1650cf2f726685da188237eda9e5345d0bd15354`는 v2로 전환하면서
XOR 바이트 키를 `salt|host|userAgent`에서 `salt|host`로 바꾸었다.
기존 플러그인은 `enc::v1::`만 디코딩하므로 v2 문자열을 JSON.parse에 넘겼고,
예외를 삼킨 뒤 수동 입력으로 떨어졌다. 이 동작은 합성 테스트 자격증명으로 재현했다.

또한 `rememberPassword=false`인 로그인은 원래부터 키가 persisted state에 없다.
로그인 성공 자체와 저장된 키 존재를 동일시했던 것이 구조적 한계다.

기존 `loadAll()`은 잘못된 키로 6개 API를 동시에 호출했다. 호스트는 실패 5회 시
30분 IP 차단을 적용한다. 재현에서 실패 요청 6개가 발생했고, 변경 후 1개로 제한됐다.
운영 서버에는 잘못된 키 반복 요청을 보내지 않았다.

## 2. 인증 경계와 변경 설계

```text
Management Center에서 Remember password 로그인
  → 동일 origin의 cli-proxy-auth (호스트가 관리하는 기존 저장소)
  → page.go의 읽기 전용 v1/v2 호환 어댑터
  → 기억됨/로그인 플래그/API base/iframe origin 확인
  → 공통 api(): 허용 경로·메서드·쿼리 검증 + 요청 직렬화
  → Authorization 헤더
  → 기존 CPA 관리자 인증·원격 접근 제한 미들웨어
  → 기존 플러그인 RPC / SQLite 처리
```

- 공개 리소스는 정적 HTML 껍데기만 제공한다. 데이터와 쓰기 API는 관리자 경계 안에 그대로 둔다.
- 새로운 키 입력 UI, 연결 버튼, 수동 인증 이벤트, `usage-stats-key`, sessionStorage 사용을 제거했다.
- standalone `managementKey` legacy 저장소 fallback과 평문/미지원 포맷 추측을 제거했다.
- `isLoggedIn=true`, `rememberPassword=true`, 정확히 같은 origin의 root API base를 요구한다.
- 저장소 접근 차단·다른 origin·키 없음은 요청 전에 실패한다.
- 401/403 또는 transport 실패/응답 본문 timeout이면 해당 키의 후속 요청을 현재 문서에서
  차단한다. 메모리 집합으로 모든 차단 키를 기억해 A→B→A 전환도 재시도하지 않는다.
  AbortController 기반 timeout을 finally에서 정리하며 자동 재시도는 없다.
- logout/storage 변경은 기존 표시를 숨기고 캐시 데이터를 비우며 대기 요청과 늦게 도착한 응답을 무효화한다.
- 키는 URL/HTML에 주입하지 않는다. 리다이렉트 거부, same-origin fetch, no-store, no-referrer,
  cookie 미전송, 요청별 15초 timeout을 적용했다.
- `host_callback_id` 및 `host.auth.*`는 변경·사용하지 않았다.

**한계:** 호스트가 기억한 키는 이미 localStorage에 가역 XOR로 존재한다.
이번 수정은 새 키 저장을 만들지 않는 것이지 호스트의 기존 저장을 없애는 것이 아니다.
새 문서/새 탭에서는 메모리의 실패 차단 상태가 초기화된다. 인증 갱신 없이 반복 재로드하지 말아야 한다.

## 3. 공식 인터페이스 검토

CPAMC v1.27.3 `PluginResourcePage.tsx`는 리소스 URL을 일반 iframe `src`로 설정하며,
키 전달·postMessage 인증 bridge·부모 API 요청 대행을 제공하지 않는다.
관리 인증은 Axios 인스턴스의 Bearer 헤더이며 cookie 기반 로그인 세션이 아니다.
따라서 `credentials: include`로 바꾸거나 HTTP resource에서 임의 토큰을 발급하는 방식은 해결책이 아니다.

메모리 전용 로그인까지 지원하려면 별도 승인한 호스트 프런트엔드 변경이 필요하다.
권장 대안은 부모가 자기 로그인으로 허용된 통계 API만 호출하고 응답만 iframe에 반환하는 방식이다.
정확한 event.source/origin, iframe과 plugin ID 결합, 경로/메서드 allowlist, 로그아웃·timeout 처리가 필요하다.
관리 키를 iframe에 전달하거나 서버 인증을 제거하는 방식은 사용하지 않는다.

## 4. SDK / ABI / RPC

| 계층 | 플러그인 | CPA v8.0.51 | 결론 |
|---|---|---|---|
| Go SDK | v7.2.95 | v8 모듈 | 무조건 업그레이드하지 않음 |
| Native C ABI | 1 | 1 | 실제 `.so` 로딩 성공 |
| RPC schema | 1 | 최대 10 | 호스트가 낮은 버전 수용; 실제 등록 성공 |
| 관리 등록 | routes/resources JSON | 동일 기본 계약 | 등록/재등록 성공 |
| 관리/리소스 경로 | `/v0/management`, `/v0/resource/plugins` | 플러그인 경로는 그대로 | `/v8`로 변경하지 않음 |
| RPC 데이터 | `{ok,result,error}`, byte body/base64 | 기본 계약 유지 | 실제 HTTP→RPC→SQLite 조회/변경 성공 |
| DB schema | 1 | 플러그인 전용 | 변경 없음 |

최신 소스 확인 시 공식 릴리스는 v8.0.63이었지만 운영 검증 대상은 v8.0.51로 고정했다.
최신 버전을 운영 버전으로 오인하지 않았다.

## 5. 수정 파일

- `page.go`: 수동 인증 제거, 저장 로그인 호환 어댑터, 공통 API 보안·오류 처리.
- `management.go`: 공개 shell/인증 경계를 설명하는 주석만 변경.
- `page_test.go`, `tests/page.test.cjs`: 실제 embedded HTML JavaScript 회귀.
- `compatibility_test.go`: 관리 등록·RPC·기간별 통계·설정·영속성 회귀(신규 11개 최상위 테스트).
  기존 동작을 고정하는 characterization test이며 제품 결함을 고쳤다는 RED→GREEN 주장과 구분한다.
- `tests/browser.integration.cjs`, `tests/README.md`: localhost 임시 환경 전용 순정 관리 화면 통합 테스트와 재현 방법.
- `Makefile`: Node 누락을 허용하지 않는 `test-ui` target 추가.
- `README.md`, `README_KO.md`: 사용법·저장 로그인 제한·SDK 호환성 명시.
- `docs/AUTH_COMPATIBILITY_KO.md`, `docs/verification-results.json`: 이 보고서와 실측 결과.

`go.mod`, `go.sum`, `plugin.go`, `abi.go`, DB 스키마·수집기·가격/환율 저장 코드는 변경하지 않았다.

## 6. 검증 결과

### 자동 테스트 및 빌드

- 변경 전: 기존 Go 테스트 34개 통과, coverage 60.9%.
- 변경 후: Go 최상위 테스트 46개 통과, Windows CGO=0 coverage 83.9%.
- 위 Go suite의 `TestPageJavaScript`가 Node 테스트 14개를 실행; 모두 통과.
- `gofmt`, `git diff --check`, `go vet ./...` 통과.
- WSL Ubuntu 22.04: `make test`, `go test -race -count=1 ./...`, `make vet` 통과.
  최초 Linux Node 부재로 JS가 skip되어, checksum 검증한 임시 Node v22.23.4를 추가한 뒤
  `make test-ui`와 race suite를 다시 실행했다. Node 14개 테스트 모두 skip 없이 통과했다.
  Windows Node와 실제 Chrome 통합 검증도 별도로 통과했다.
- 최초 WSL 빌드는 중첩 셸에서 임시 디렉터리 변수가 비어 실패했다. 절대 경로로 수정한
  재실행은 성공했고, 그 성공 산출물로 이후 통합 테스트를 수행했다.
- `make build`: Go 1.26.5, CGO=1, GCC 11, linux/amd64 ELF shared library 생성.
- `cliproxy_plugin_init` 등 C export, libc 의존성 확인. 바이너리 요구 glibc는 최대 2.34.
- 독립 리뷰 1차에서 transport 실패 후 queue 진행, 거부된 키 재사용, 로그아웃 후 설정 창
  재개 문제가 발견됐다. 각 실패를 재현한 뒤 보완했고 14개 JS 테스트·전체 Go/race/vet/build 및
  최종 산출물의 실제 Chrome/CPA 통합을 모두 재실행해 통과했다. 독립 재리뷰도 통과했으며,
  재검토 범위에서 security_concerns/logic_errors가 없고 14개 Node 테스트가 skip 없이 통과했다.

### 실제 CPA/CPAMC 격리 통합

실제 공식 CPA v8.0.51 바이너리와 공식 CPAMC v1.27.3 HTML을 다운로드하여 checksum 검증 후 사용했다.
테스트 서버는 loopback `127.0.0.1:18317`에서만 실행하고, 임시 키·별도 DB·별도 access.log를 사용했다.
CPAMC 로그인 UI에서 기억 기능을 선택한 뒤 실제 iframe을 열었다. API mocking이 아니다.

| 번호 | 항목 | 실측 결과 |
|---|---|---|
| 1 | 플러그인 등록 | 실제 `.so` 등록 및 enabled 확인 |
| 2 | 메뉴 | 리소스 메뉴 링크 표시·이동 확인; 아래 표기 제한 참고 |
| 3 | 자동 로딩 | 플러그인 키 입력 없이 6종 조회·표시 |
| 4 | 24시간 | fixture 1건 |
| 5 | 7일 | fixture 2건 |
| 6 | 30일 | fixture 3건 |
| 7 | 전체 | fixture 4건 |
| 8 | 모델별 토큰 | 2개 모델, 합계 6,000,000 토큰 |
| 9 | 모델별 비용 | 합계 USD 15.90; 기존 비용의 암묵 재계산 없음 |
| 10 | USD/KRW | $15.90 ↔ ₩22,260 표시 |
| 11 | 가격 규칙 | 관리 화면 PUT 후 API GET read-back 확인 |
| 12 | 환율 | 관리 화면 PUT 후 1,400 read-back 확인 |
| 13 | Health | healthy=true 및 진단 영역 표시 |
| 14 | 정리 | 임시 400일 전 fixture 1건 삭제, 집계 1건 생성 |
| 15 | 서버 재시작 | 실제 SIGTERM/재시작 후 통계·가격·환율·원본 로그 hash 보존 |
| 16 | 플러그인 재등록 | 실제 disable/enable 후 등록·라우트·데이터 보존 |

보안: 11개 관리자 API의 무인증 요청 모두 401. 유효한 키라도 원격 제한 조건에서는 403.
테스트용 trusted loopback proxy에서 문서용 원격 IP를 전달해 allow-remote=false를 검증했다.
브라우저 pageerror 0, 키가 포함된 요청 URL 0, 별도 플러그인 저장 키 0.
추가로 실제 Chrome의 다른 문서 storage 이벤트와 지연 응답으로 로그아웃 후 설정 창이
재개되지 않음을 확인했다. 연결 실패를 주입한 별도 테스트는 요청 1회 후 queue 중지를 확인했다.
정상 데이터 검증은 실제 CPA 응답이며, 이 추가 경계 검사에만 타이밍/transport 주입을 사용했다.
수정 전 동일 Chrome 검사에서 설정 창이 재개되는 실패를 관찰했고, 최종 바이너리에서는 통과했다.
각 검사 결과는 `verification-results.json`에 기록했다.

## 7. 산출물과 적용

산출물: `dist/usage-statistics.so` (linux/amd64, CGO, glibc>=2.34).
기존 플러그인 버전 문자열은 `0.2.0`을 유지했으므로 이 로컬 수정본은 버전명만으로
식별하지 말고 아래 checksum으로 구분한다. Git 릴리스·태그·commit은 만들지 않았다.
검증된 바이너리 SHA-256:

```
74685e6371eb8b481cb2cadbcd9a87a3d082fd9586811e1c6f6d67553ef046d2
```

운영 OS/아키텍처/libc 및 Docker 여부는 URL만으로 확인할 수 없었다.
따라서 위 `.so`를 운영에 바로 복사하지 말고 `uname -m`, libc/runtime 이미지,
실제 plugin 파일 경로와 data/log mount를 먼저 확인해야 한다. 다른 플랫폼은 해당 타깃에서 재빌드한다.

적용 순서:

1. 서비스/컨테이너·실제 plugins 경로·DB/log volume을 확인한다.
2. 정지 상태의 일관된 DB 백업(필요 시 WAL/SHM 포함)과 기존 플러그인 백업을 준비한다.
3. 동일 타깃에서 `make test`, `make test-ui`, `make build` 또는 `make docker-build`를 수행한다.
4. 서비스가 플러그인을 사용하지 않는 상태에서 **플러그인 파일만** 교체한다. 실행 중인 `.so`를 truncate/덮어쓰기하지 않는다.
5. 설정·DB·access.log 경로를 유지한 채 해당 서비스만 재시작하고 등록·health를 확인한다.
6. `https://api.kuco.dev/management.html`에서 비밀번호 기억 로그인 후 Usage & Cost를 연다.
7. 실패하면 이전 플러그인으로 되돌린다. DB/log 삭제나 재초기화는 필요 없다.

**주의:** 기존 플러그인은 시작 시 수집과 retention cleanup을 수행한다. 따라서 재시작이
모든 기존 행을 무조건 보존하는 것은 아니다. 기존 보존 기간을 검토하고 백업 후 적용해야 한다.
이번 작업에서 운영 DB/log는 열거나 정리하지 않았다.

## 8. 남은 제한사항

- 운영 사이트는 진단 브라우저에서 로그인 화면이었다. 수정본은 운영에 배포하지 않았으므로
  **운영 계정의 로그인 후 통계 조회는 검증 완료라고 주장하지 않는다.** 동일 버전 격리 통합은 통과했다.
- 순정 호스트의 플러그인 목록 JSON escaping 때문에 사이드바가 `Usage &amp; Cost`로 표시된다.
  메뉴 링크/iframe은 정상이다. 기존 호스트 표시 문제이며 본체 수정 금지 범위에서 그대로 두었다.
- 기존 summary/timeseries/models는 상세 usage_events만 합산한다. cleanup 후 daily aggregate를
  전체 기간 조회에 다시 합치는 개선은 이번 인증 작업에 포함하지 않았다.
- 기존 Windows 로그 rotation identity, future DB schema 거부 등 별도 위험은 수정하지 않았다.
- 현재 페이지 실패 차단은 문서 수명에 한정된다. 여러 탭/반복 재로드에 대한 전역 차단은 없다.
- 로컬 검증을 위해 WSL에 C 빌드 도구를 설치했고, 임시 경로에 Go/toolchain/테스트 서버를 만들었다.
  운영 CLIProxyAPI나 다른 로컬 프로젝트는 수정하지 않았다.

## 근거 소스

1. [CPAMC v1.27.3 encryption.ts](https://github.com/router-for-me/Cli-Proxy-API-Management-Center/blob/953fb2444350c6c36052dda46cac0abce6b23ea6/src/utils/encryption.ts)
2. [CPAMC useAuthStore.ts](https://github.com/router-for-me/Cli-Proxy-API-Management-Center/blob/953fb2444350c6c36052dda46cac0abce6b23ea6/src/stores/useAuthStore.ts)
3. [PluginResourcePage.tsx](https://github.com/router-for-me/Cli-Proxy-API-Management-Center/blob/953fb2444350c6c36052dda46cac0abce6b23ea6/src/features/plugins/PluginResourcePage.tsx)
4. [CPA v8.0.51 관리 인증](https://github.com/router-for-me/CLIProxyAPI/blob/7cad1cb7df48c6c5ffb7ff0b34ef8198806115bc/internal/api/handlers/management/handler.go)
5. [플러그인 management/resource 경계](https://github.com/router-for-me/CLIProxyAPI/blob/7cad1cb7df48c6c5ffb7ff0b34ef8198806115bc/internal/api/server_management.go)
6. [RPC schema 하위 호환](https://github.com/router-for-me/CLIProxyAPI/blob/7cad1cb7df48c6c5ffb7ff0b34ef8198806115bc/internal/pluginhost/rpc_client.go)
7. [ABI/schema 버전](https://github.com/router-for-me/CLIProxyAPI/blob/7cad1cb7df48c6c5ffb7ff0b34ef8198806115bc/sdk/pluginabi/types.go)
