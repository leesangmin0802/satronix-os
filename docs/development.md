# Moa Server OS 개발 안내

개발에 필요한 작업 규칙과 프로젝트 구조는 [AGENTS.md](../AGENTS.md), 전체 개발 계획은 [PLAN.md](../PLAN.md)에 정리되어 있습니다.

## 개발 환경

Go 1.24 이상, Node.js 22.12 이상과 npm, Make가 필요합니다.

저장소의 최상위 디렉터리에서 다음 명령을 실행합니다.

```sh
make build
make test
```

API 바이너리는 `build/moa-api`, 웹 빌드 결과는 `web/dist/`에 생성됩니다.

### 로컬 실행

```sh
./build/moa-api
```

API는 기본적으로 `127.0.0.1:8080`에서 실행되며 `GET /api/health`에 응답합니다.

별도 터미널에서 웹 UI를 실행합니다.

```sh
npm --prefix web run preview -- --host 127.0.0.1
```

브라우저에서 `http://127.0.0.1:4173`에 접속하세요. 이 단계의 UI는 서버 상태를 조회하기 전의 기본 화면입니다.

### 프런트엔드 설정

- 대시보드의 MB, GB, TB 단위 선택은 1,000배씩 환산되며 브라우저에 저장됩니다.
- 로고 이미지는 `web/public/brand/`에 추가하며 `web/src/brand.ts`의 `brandLogoUrl`에서 지정합니다.

## 의존성 라이선스

전체 웹 의존성 및 버전은 [`web/package-lock.json`](../web/package-lock.json)에 기록합니다.

- React, React DOM, React 타입 정의, Vite — MIT
- TypeScript — Apache-2.0
- 웹 빌드 도구의 전이 의존성 — MIT, Apache-2.0, MPL-2.0(lightningcss), ISC, BSD-3-Clause

Go API는 Go 표준 라이브러리를 사용합니다.
