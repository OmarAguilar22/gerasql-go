<p align="center"><b>English</b> · <a href="https://github.com/OmarAguilar22/gerasql-go/blob/master/README.es.md">Español</a></p>

# gerasql-go

GeraSQL connector for Go 1.21 or later. It has no dependencies.

## Install

```
go get github.com/OmarAguilar22/gerasql-go
```

## Use

The server must be running and listening on the network. It shows the fingerprint (`huella`) when it starts, and the network key is in its `llave.red` file. Do not write the key or the password in your code.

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
// r.Filas for a SELECT; r.Mensaje for anything else
```

- Pass values with `?`, without quotes. **Do not paste user input into the SQL:** it would allow SQL injection.
- It is not a `database/sql` driver.
- If two columns have the same name, only the last one is kept: use `AS`.
- A connection handles one query at a time; the others wait their turn.

| GeraSQL | Go |
|---|---|
| `INT` and `BIGINT`, `FLOAT`, `BOOL` | `int64`, `float64`, `bool` |
| `JSON` | `json.RawMessage` |
| `BLOB` | `[]byte` |
| `DECIMAL`, dates, `UUID` and `TEXT` | `string` |
| `NULL` | `nil` |

## Test

The tests need a real server. From the GeraSQL folder, already compiled:

```
java -cp "target/classes;target/test-classes" com.gerasql.ConectorCheck go test -C ../gerasql-go -count=1 .
```

On Linux and macOS, the separator is `:` instead of `;`.

## License

[MIT](https://github.com/OmarAguilar22/gerasql-go/blob/master/LICENSE): anyone can use, modify and distribute it.
