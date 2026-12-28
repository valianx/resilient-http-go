# Configurar el cliente

Crea una instancia con `resilienthttp.New(Options{...})` y reutilízala. Cada operación recibe un *http.Request nuevo. Ejecuta `go test -run ExampleClient_Do -v` para ver el [ejemplo](../example_test.go) de recuperación tras un 503.

| Opción | Por defecto | Uso |
|---|---|---|
| Attempts | 1 | Entre 1 y 100, incluido el primer envío |
| Timeout / Budget | 10 s / 30 s | Tiempo por intento y plazo total, sujetos al contexto |
| InitialDelay / MaxDelay | 1 s / 30 s | Base y techo del backoff, máximo 24 h |
| MaxRetryAfter | 1 min | No adelantar el envío si el servidor pide esperar más |
| Backoff | exponential | También linear y constant |
| Jitter | full | También equal, decorrelated y none |
| MaxBytes | 1 MiB | Límite del cuerpo exitoso, máximo 1 GiB |
| Statuses | 408, 429, 500, 502, 503, 504 | Una lista vacía desactiva reintentos por estado |
| RetryWrites | false | POST y PATCH requieren además Idempotency-Key única y cuerpo repetible |
| Allow | nil | Puede impedir un reintento |
| Observe | nil | Recibe request, response, retry y failure de forma síncrona |
| Transport | http.DefaultTransport | Inyecta un RoundTripper compatible con cancelación |

Un cero numérico selecciona el valor predeterminado. Configura los callbacks para uso concurrente y evita operaciones bloqueantes. Do cierra los cuerpos y entrega una Response con Status, Header, Body, Attempts y RequestID en caso de éxito.

## Diagnóstico

Usa `var failure *resilienthttp.Error` y `errors.As(err, &failure)`. Kind distingue setup, network y response. El evento incluye Class, Status, Attempt, Delay y Elapsed. Para distinguir cancelación y vencimiento usa errors.Is. La respuesta exitosa puede contener información privada.

## Casos de uso

- Lecturas con límite de tiempo. Define Budget por debajo del tiempo disponible en el servicio llamador y transmite su contexto a http.NewRequestWithContext.
- Escrituras. Si el servidor deduplica, conserva una clave distinta por operación lógica en req.Header.Set("Idempotency-Key", key). Para un cuerpo JSON usa bytes.NewReader con contenido inmutable.
- Instrumentación. Inyecta sdk.Transport(nil) en Transport. La librería HTTP se mantiene independiente del SDK.
