# resilient-http-go

Cliente HTTP Go sin dependencias externas. Primer puerto del [original 2.2.1](https://github.com/valianx/resilient-http/tree/31061ac). Requiere Go 1.27.1 o compatible. El módulo es github.com/valianx/resilient-http-go y se versiona de forma independiente.

## Instalación

```sh
go get github.com/valianx/resilient-http-go@main
```

Hasta el primer tag, Go fija una pseudoversión en tu go.mod.

[Guía técnica](docs/API.md) · [Arquitectura y reglas](docs/GOVERNANCE.md) · [Ejemplo ejecutable](example_test.go) · [Cómo aportar](CONTRIBUTING.md) · [Seguridad](SECURITY.md) · [Cambios](CHANGELOG.md) · [Licencia MIT](LICENSE)

## Ejemplo

```go
package main

import (
    "context"
    "fmt"
    "net/http"
    "time"
    rh "github.com/valianx/resilient-http-go"
)

func main() {
    client, err := rh.New(rh.Options{
        Attempts: 3, Timeout: 2*time.Second, Budget: 6*time.Second,
        InitialDelay: 200*time.Millisecond,
        Observe: func(e rh.Event) { fmt.Println(e.Phase, e.Attempt, e.Status) },
    })
    if err != nil { panic(err) }
    req, err := http.NewRequestWithContext(context.Background(), "GET", "https://example.org/", nil)
    if err != nil { panic(err) }
    res, err := client.Do(req)
    if err != nil { fmt.Println(err); return }
    fmt.Println(res.Status, res.Attempts)
}
```

## Política

- Un intento por defecto. Timeout por intento de 10 s, presupuesto global de 30 s y límite de respuesta de 1 MiB. Si el contexto vence antes, manda ese plazo. El transporte y los callbacks personalizados deben cooperar con la cancelación. Los observadores son síncronos y sus pánicos se aíslan.
- Con Attempts mayor que uno se admiten GET, HEAD, OPTIONS, PUT y DELETE. Si el servidor trata PUT o DELETE como operaciones no idempotentes usa un único intento o veta con Allow. Por defecto se reintentan 408, 429, 500, 502, 503, 504, EOF y timeouts transitorios. Statuses vacío desactiva reintentos por estado.
- Para repetir POST o PATCH activa RetryWrites y fija una única cabecera Idempotency-Key no vacía mediante req.Header.Set. Usa una clave por operación lógica y consérvala en reenvíos. El servidor debe deduplicar por esa clave. Un timeout no prueba que la operación falló. Si no hay garantía en origen deja RetryWrites desactivado. El transporte estándar puede hacer reenvíos internos de conexiones reutilizadas según [net/http.Transport](https://pkg.go.dev/net/http#Transport). Attempts cuenta llamadas RoundTrip.
- Con cuerpo se requiere GetBody para repetirlo. NewRequest lo proporciona para strings.Reader y bytes.Reader. Do consume y cierra el cuerpo. No modifiques la solicitud durante la operación.
- Backoff exponential, linear o constant. Jitter full, equal, decorrelated o none. Inicio 1 s, máximo 30 s. Retry-After admite segundos y fecha HTTP. Se respeta el mínimo indicado y se aborta el reintento ante valores inválidos, superiores a 60 s por defecto o que excedan el presupuesto.
- Solo 2xx devuelve Response. No se siguen redirecciones. Los errores *rh.Error y los eventos solo exponen metadatos acotados, sin URL, cuerpo, claves o cabeceras. Usa errors.As y errors.Is con context.Canceled o context.DeadlineExceeded. Las respuestas exitosas contienen datos sin filtrar que no debes registrar.

## Paridad y límites

Se contrastaron los contratos npm, el motor y las pruebas de retry-engine, hooks, signals y errores del original. Las pruebas Go cubren cancelación, tiempos, POST, límites, observadores y redacción. Las diferencias son deliberadas. Se usa http.Request para cualquier verbo, contexto para plazos, bytes para la respuesta, un único observador de eventos y Allow como veto. Sin streams de respuesta, validadores de estado personalizados, generación automática de claves, modificación de peticiones desde hooks ni política configurable de mostrar secretos. El backoff exponencial usa factor dos.

La composición es opcional. Pasa `sdk.Transport(nil)` de [resilient-otel-go](https://github.com/valianx/resilient-otel-go) en Options.Transport. Cada intento genera su propio span sin añadir dependencias a este módulo. La prueba conjunta se encuentra en el otro repositorio.
