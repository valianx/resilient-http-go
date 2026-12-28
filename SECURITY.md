# Seguridad

Para comunicar una vulnerabilidad, abre un [informe privado en GitHub](https://github.com/valianx/resilient-http-go/security/advisories/new). Evita issues y PR públicos para estos casos.

Incluye el tag o SHA, versión de Go, plataforma, impacto y una reproducción mínima con datos ficticios. Nunca adjuntes credenciales, cuerpos reales, archivos de entorno ni trazas de clientes. Si ya se expuso una clave, revócala antes de compartir el informe.

Hasta el primer lanzamiento se revisan reportes sobre main. Son especialmente relevantes los envíos duplicados, la pérdida de cancelación y la aparición de datos de petición en errores u observadores. El consumidor debe proteger los datos de respuestas exitosas.
