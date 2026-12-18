# LogOps — Backend (مرحله اول)

یک آزمایشگاه آموزشی مدیریت لاگ با پنج سرویس Go که با Core NATS ارتباط دارند. هدف این نسخه آن است که یک جریان واقعی‌نما برای ثبت سفارش، پرداخت آزمایشی و اعلان بسازیم تا در مرحله بعد لاگ‌های آن را با Grafana Alloy، Loki و Grafana جمع‌آوری و تحلیل کنیم.

## معماری

```text
Client (HTTP)
      |
API Gateway :8080
      |
      +--- NATS request/reply ---> Auth Service
      |
      +--- NATS request/reply ---> Order Service
                                     |
                                     +--- NATS request/reply ---> Payment Service
                                     |
                                     +--- NATS publish ---------> Notification Service

All 5 Go services ---> stdout as JSON lines
```

- **API Gateway:** تنها نقطه ورود HTTP، اعتبارسنجی درخواست، احراز هویت از طریق NATS و تولید شناسه رهگیری. هیچ اتصال مستقیمی بین Gateway و پورت HTTP سایر سرویس‌ها وجود ندارد.
- **Auth Service:** نام کاربری و رمز عبور آزمایشی را بررسی می‌کند. در صورت موفقیت، توکنی تصادفی با اعتبار یک ساعت ایجاد می‌کند. همچنین از طریق NATS اعتبار توکن را بررسی می‌کند.
- **Order Service:** سفارش را در حافظه ثبت می‌کند. مبلغ را سمت سرور محاسبه می‌کند (۱۰ یورو به ازای هر واحد)، نتیجه پرداخت را از NATS دریافت می‌کند و وضعیت نهایی را ذخیره می‌کند.
- **Payment Service:** پرداخت واقعی انجام نمی‌دهد؛ بسته به سناریوی انتخاب‌شده، موفقیت، رد پرداخت یا تأخیر را شبیه‌سازی می‌کند.
- **Notification Service:** رویداد تغییر وضعیت سفارش را به شکل غیرهمزمان دریافت می‌کند و نتیجه را در لاگ می‌نویسد. پیامک یا ایمیل واقعی ارسال نمی‌شود.

## راه‌اندازی با Docker Compose

پیش‌نیاز: Docker Engine یا Docker Desktop و افزونه Docker Compose v2. در macOS می‌توان از Terminal استفاده کرد. دستورات زیر را در پوشه ریشه پروژه اجرا کنید.

```bash
cp .env.example .env
docker compose up -d --build
docker compose ps
curl -i http://127.0.0.1:8080/readyz
```

خروجی آمادگی پس از ثبت همه اشتراک‌های NATS:

```json
{"status":"ready"}
```

فقط Gateway روی آدرس محلی میزبان منتشر می‌شود. NATS و مانیتورینگ داخلی آن از بیرون شبکه Compose در دسترس نیستند. مقادیر ورود پیش‌فرض صرفاً برای محیط آزمایشگاهی هستند.

### آزمایش خودکار

```bash
bash scripts/demo.sh
python3 scripts/smoke_test.py
python3 scripts/traffic.py --count 30 --interval 0.25
```

برای اجرای اسکریپت‌ها به Python 3 نیاز است و اسکریپت demo به curl نیز نیاز دارد. اگر نام کاربری یا رمز را در Compose تغییر دادید، آن‌ها را در محیط اجرای اسکریپت‌ها نیز تنظیم کنید.

### اجرای دستی بدون Docker (اختیاری)

به Go 1.23 یا سازگار و باینری nats-server نیاز دارید:

```bash
go mod download
go build -o bin/logops ./cmd/logops
nats-server -a 127.0.0.1 -p 4222
```

در پنج ترمینال جدا در ریشه پروژه، دستورات زیر را اجرا کنید. هر دستور یک پردازه مستقل است.

```bash
SERVICE=auth-service DEMO_PASSWORD=logops-demo-only ./bin/logops
SERVICE=order-service ./bin/logops
SERVICE=payment-service ./bin/logops
SERVICE=notification-service ./bin/logops
SERVICE=api-gateway HTTP_ADDR=127.0.0.1:8080 ./bin/logops
```

## API

| Method | Path | Authorization | نتیجه |
|---|---|---|---|
| GET | /healthz | ندارد | زنده بودن Gateway |
| GET | /readyz | ندارد | بررسی NATS و آمادگی هر چهار سرویس |
| POST | /api/v1/auth/login | ندارد | دریافت توکن |
| POST | /api/v1/orders | Bearer | ساخت سفارش و شبیه‌سازی پرداخت |
| GET | /api/v1/orders/{id} | Bearer | دریافت سفارش متعلق به کاربر |

### ۱. دریافت توکن

```bash
curl -sS -X POST http://127.0.0.1:8080/api/v1/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"username":"demo","password":"logops-demo-only"}'
```

مقدار access_token را در متغیر TOKEN قرار دهید. اگر jq نصب است می‌توانید مستقیم دریافت کنید:

```bash
TOKEN=$(curl -fsS http://127.0.0.1:8080/api/v1/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"username":"demo","password":"logops-demo-only"}' | jq -r '.access_token')
```

### ۲. ساخت سفارش

```bash
curl -i -X POST http://127.0.0.1:8080/api/v1/orders \
  -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  -H 'X-Trace-ID: demo-001' \
  -d '{"product":"headphones","quantity":2,"payment_mode":"success"}'
```

سه مقدار قابل قبول برای payment_mode:

| مقدار | وضعیت نهایی سفارش | رفتار شبیه‌سازی‌شده |
|---|---|---|
| success | paid | پرداخت تأیید می‌شود |
| decline | payment_failed | پرداخت رد می‌شود و ERROR ثبت می‌شود |
| timeout | payment_unknown | پرداخت در ۲٫۵ ثانیه پاسخ نمی‌دهد و مهلت سرویس سفارش ۱٫۲ ثانیه است |

در هر سه حالت سفارش ساخته می‌شود، بنابراین HTTP 201 برگردانده می‌شود و وضعیت پرداخت داخل JSON مشخص است. این کار عمدی است: رد پرداخت با ناتوانی در ساخت سفارش یکسان نیست. در حالت Timeout، وضعیت نامعلوم است و شمارش آن به‌عنوان پرداخت قطعی ناموفق ممکن است در یک سیستم واقعی باعث پرداخت مجدد اشتباه شود.

نمونه پاسخ (مقادیر id و زمان در اجرا متفاوت‌اند):

```json
{
  "id": "ord-example",
  "user_id": "demo-user",
  "product": "headphones",
  "quantity": 2,
  "amount_cents": 2000,
  "currency": "EUR",
  "status": "paid",
  "created_at": "2026-12-17T20:00:00Z"
}
```

### ۳. دریافت سفارش

```bash
ORDER_ID="شناسه واقعی سفارش را قرار دهید"
curl -sS "http://127.0.0.1:8080/api/v1/orders/$ORDER_ID" \
  -H "Authorization: Bearer $TOKEN"
```

## ارتباط NATS

| Subject | Pattern | مصرف‌کننده |
|---|---|---|
| logops.auth.login | Request/Reply | Auth |
| logops.auth.validate | Request/Reply | Auth |
| logops.order.create | Request/Reply | Order |
| logops.order.get | Request/Reply | Order |
| logops.payment.process | Request/Reply | Payment |
| logops.events.order.updated | Pub/Sub | Notification |
| logops.ready.<service> | Request/Reply | هر سرویس |

در request/reply فرستنده منتظر پاسخ می‌ماند و برای هر درخواست timeout داریم. در pub/sub فرستنده منتظر نتیجه اعلان نمی‌ماند. Core NATS تحویل پایدار و بازیابی پیام‌های قدیمی را تضمین نمی‌کند.

قالب پیام داخلی:

```json
{
  "trace_id": "demo-001",
  "user_id": "demo-user",
  "data": {
    "product": "headphones",
    "quantity": 2,
    "payment_mode": "success"
  }
}
```

Gateway وضعیت احراز هویت را کنترل می‌کند و شناسه کاربر معتبر را در Envelope می‌گذارد. برای این آزمایشگاه NATS یک شبکه داخلی قابل اعتماد است؛ در محیط جدی باید NATS credentials و subject permissions هم تنظیم شوند.

## لاگ‌گیری و شناسه رهگیری

تمام پردازه‌های Go از log/slog استفاده می‌کنند و JSON را به stdout می‌نویسند. Docker با درایور json-file لاگ‌ها را نگه می‌دارد و چرخش فایل در Compose تنظیم شده است.

نمونه مفهومی یک خط لاگ:

```json
{"time":"2026-12-17T20:00:00Z","level":"ERROR","msg":"payment declined","service":"payment-service","trace_id":"demo-001","subject":"logops.payment.process","order_id":"ord-example","amount_cents":2000,"error_code":"payment_declined"}
```

| فیلد | کاربرد |
|---|---|
| time | زمان رخداد |
| level | DEBUG / INFO / WARN / ERROR |
| msg | شرح رخداد |
| service | نام سرویس |
| trace_id | شناسه مشترک درخواست در چند سرویس |
| subject | Subject مربوط به NATS |
| duration_ms | مدت پاسخ‌دهی عملیات در لاگ تکمیل RPC یا HTTP |
| status | کد HTTP یا کد خطای درخواست |
| error_code | کد خطای قابل جست‌وجو |
| order_id و order_status | شناسه و وضعیت سفارش در لاگ مربوط به آن |

برای مشاهده تمام لاگ‌ها:

```bash
docker compose logs -f api-gateway auth-service order-service payment-service notification-service
```

برای پیدا کردن تمام رخدادهای یک درخواست که در مثال بالا با demo-001 ارسال شد:

```bash
docker compose logs --no-log-prefix api-gateway auth-service order-service payment-service notification-service | grep '"trace_id":"demo-001"'
```

رمز عبور، توکن و بدنه درخواست یا پاسخ خام در لاگ‌ها ثبت نمی‌شوند. Gateway شناسه نامعتبر را جایگزین می‌کند. در مرحله بعد، Alloy این JSONها را دریافت می‌کند، Loki آن‌ها را ذخیره می‌کند و Grafana آن‌ها را نمایش می‌دهد. بهتر است service و level به‌عنوان labelهای کم‌تنوع استفاده شوند و trace_id به‌عنوان فیلد JSON باقی بماند، نه یک label با تنوع زیاد.

## ساختار فایل‌ها

```text
logops-backend/
├── cmd/logops/main.go         # راه‌اندازی پردازه بر اساس SERVICE
├── internal/
│   ├── model/                 # DTO و قراردادهای مشترک
│   ├── bus/                   # NATS RPC، publish و ثبت لاگ
│   ├── platform/              # JSON logger
│   ├── gateway/               # HTTP API و middleware
│   └── services/              # auth، order، payment، notification
├── scripts/                   # demo، smoke test، traffic generator
├── Dockerfile
├── compose.yaml
├── .env.example
├── go.mod
├── go.sum
└── README.md
```

کد راه‌اندازی مشترک است اما هر سرویس در Compose به شکل یک کانتینر و پردازه مستقل اجرا می‌شود. این انتخاب برای ساده‌تر نگه داشتن مرحله آموزشی اول است.

## تست‌ها

```bash
go test ./...
go vet ./...
python3 scripts/smoke_test.py
```

نتیجه بررسی هنگام ساخت پروژه:
- کامپایل و تست‌های Go موفق بودند.
- NATS Server 2.11.8 واقعی و پنج پردازه Go مستقل اجرا شدند.
- مسیر موفق، رد پرداخت، Timeout، ورودی نامعتبر، احراز هویت و دریافت سفارش آزمایش شدند.
- یک Trace ID مشترک در لاگ JSON هر پنج پردازه به‌طور ماشینی بررسی شد.
- اجرای Docker Compose در محیط ساخت امکان‌پذیر نبود؛ فایل Compose برای اجرای محلی آماده شده اما خود کانتینرها آزمایش نشده‌اند.

## محدودیت‌ها و مراحل بعدی

این یک MVP آموزشی محلی است، نه سرویس فروشگاه واقعی:
- سفارش‌ها و توکن‌ها در RAM قرار دارند و با ری‌استارت پاک می‌شوند؛ Auth و Order را فعلاً چند Replica نکنید.
- پرداخت و اعلان شبیه‌سازی هستند. اطلاعات کارت یا پرداخت واقعی وارد نکنید.
- تحویل رویدادها از Core NATS به شکل best-effort است؛ صف پایدار، outbox، idempotency و reconciliation پیاده نشده‌اند.
- رمز پیش‌فرض آموزشی است؛ TLS، احراز هویت NATS، rate limiting، کاربران پایدار و مدیریت امن رمزها باید در نسخه عملیاتی اضافه شوند. نسخه‌های وابستگی و ایمیج‌ها برای بازتولید محیط آزمایش پین شده‌اند؛ پیش از استفاده واقعی به نسخه‌های پشتیبانی‌شده به‌روزرسانی و بررسی امنیتی کنید.
- Grafana، Loki، Alloy و داشبورد هنوز اضافه نشده‌اند، چون این فاز فقط بک‌اند است.

## توقف

```bash
docker compose down
```
