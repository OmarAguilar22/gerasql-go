<p align="center"><a href="https://github.com/OmarAguilar22/gerasql-go/blob/master/README.md">English</a> · <b>Español</b></p>

# gerasql-go

Conector de GeraSQL para Go 1.21 o posterior. No tiene dependencias.

## Instalar

```
go get github.com/OmarAguilar22/gerasql-go
```

## Usar

El servidor debe estar en marcha y escuchando por red. La huella la muestra al arrancar, y la clave de red está en su archivo `llave.red`. No escribas la clave ni la contraseña en el código.

```go
import gerasql "github.com/OmarAguilar22/gerasql-go"

db, err := gerasql.Conectar(gerasql.Datos{
	Host: "192.168.0.10", Port: 5454,
	Huella: os.Getenv("HUELLA"), ClaveDeRed: os.Getenv("CLAVE_DE_RED"),
	Usuario: "ana", Password: os.Getenv("CLAVE"),
})
if err != nil {
	log.Fatal(err)
}
defer db.Close()

r, err := db.Query("SELECT * FROM pedidos WHERE cliente = ?", nombre)
// r.Filas en un SELECT; r.Mensaje en lo demás
```

- Pasa los valores con `?`, sin comillas. **No pegues en el SQL datos escritos por un usuario:** permitiría una inyección SQL.
- No es un driver de `database/sql`.
- Si dos columnas se llaman igual, solo queda la última: usa `AS`.
- Una conexión atiende una consulta a la vez; las demás esperan su turno.

| GeraSQL | Go |
|---|---|
| `INT` y `BIGINT`, `FLOAT`, `BOOL` | `int64`, `float64`, `bool` |
| `JSON` | `json.RawMessage` |
| `BLOB` | `[]byte` |
| `DECIMAL`, fechas, `UUID` y `TEXT` | `string` |
| `NULL` | `nil` |

## Probar

Las pruebas necesitan un servidor de verdad. Desde la carpeta de GeraSQL, ya compilado:

```
java -cp "target/classes;target/test-classes" com.gerasql.ConectorCheck go test -C ../gerasql-go -count=1 .
```

En Linux y macOS, el separador es `:` en vez de `;`.

## Licencia

[MIT](https://github.com/OmarAguilar22/gerasql-go/blob/master/LICENSE): cualquiera puede usarlo, modificarlo y distribuirlo.
