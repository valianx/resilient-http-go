# Arquitectura y reglas de HTTP

[client.go](../client.go) valida Options, aplica los límites y ejecuta una llamada RoundTrip por intento. [delay.go](../delay.go) calcula la espera y valida Retry-After en segundos o fecha HTTP. Las decisiones de orquestación pertenecen al consumidor.

1. El contexto cancelado detiene los envíos y las esperas. La demora nunca puede agotar el presupuesto restante.
2. El método, el estado o error y la capacidad de repetir el cuerpo determinan si se puede reintentar. Allow solo puede vetar la decisión. Los streams sin GetBody se envían una vez.
3. POST y PATCH requieren autorización explícita y una clave estable. La clave no garantiza deduplicación sin soporte del servidor. El transporte subyacente puede repetir internamente una conexión reutilizada.
4. Un RequestID agrupa los intentos. El AttemptID cambia en cada intento. Los observadores reciben metadatos sin URL, cuerpo, cabeceras ni texto del error original.
5. Mantén la biblioteca estándar como única dependencia. Las integraciones se componen mediante http.RoundTripper.

[Pruebas de comportamiento](../client_test.go) · [Cómo aportar](../CONTRIBUTING.md)
