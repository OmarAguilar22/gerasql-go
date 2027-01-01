package gerasql

import (
	"encoding/base64"
	"encoding/json"
	"math"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// La ejecuta ConectorCheck, en el repositorio de GeraSQL, que arranca un servidor de verdad
func TestConector(t *testing.T) {

	if os.Getenv("PUERTO") == "" {
		t.Skip("se ejecuta con ConectorCheck")
	}

	puerto, _ := strconv.Atoi(os.Getenv("PUERTO"))
	datos := Datos{"127.0.0.1", puerto, os.Getenv("HUELLA"), os.Getenv("CLAVE_DE_RED"), "admin", os.Getenv("CLAVE")}

	falla := func(texto string, err error) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), texto) {
			t.Fatalf("se esperaba el error %q y llegó %v", texto, err)
		}
	}

	mala := datos
	mala.Huella = strings.Repeat("00", 32)
	_, err := Conectar(mala)
	falla("huella desconocida", err)

	mala = datos
	mala.ClaveDeRed = base64.StdEncoding.EncodeToString(make([]byte, 32))
	_, err = Conectar(mala)
	falla("", err)

	mala = datos
	mala.Password = "contraseña-mala"
	_, err = Conectar(mala)
	falla("incorrectos", err)

	db, err := Conectar(datos)
	if err != nil {
		t.Fatal(err)
	}

	query := func(sql string, valores ...any) *Resultado {
		t.Helper()
		r, err := db.Query(sql, valores...)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	filas := func(esperado []map[string]any, sql string, valores ...any) {
		t.Helper()
		if r := query(sql, valores...); !reflect.DeepEqual(r.Filas, esperado) {
			t.Fatalf("se esperaba %v y llegó %v", esperado, r.Filas)
		}
	}
	type fila = map[string]any

	query("CREATE TABLE clientes (id INT PRIMARY KEY, nombre TEXT)")
	ataque := "Ñandú 'x'); DROP TABLE clientes; --"
	if r := query("INSERT INTO clientes VALUES (?, ?)", 1, ataque); !strings.Contains(r.Mensaje, "insertado") {
		t.Fatal(r.Mensaje)
	}
	query("INSERT INTO clientes VALUES (?, ?)", -2, nil)
	filas([]fila{{"id": int64(1), "nombre": ataque}}, "SELECT * FROM clientes WHERE nombre = ?", ataque)
	filas([]fila{{"nombre": nil}}, "SELECT nombre FROM clientes WHERE id = ?", -2)
	filas(nil, "SELECT id FROM clientes WHERE id = ?", 99)

	// Un ? entre comillas es texto
	filas([]fila{{"a": "it's ?", "b": "?"}}, "SELECT 'it''s ?' AS a, ? AS b", "?")
	_, err = db.Query("SELECT ?")
	falla("no coincide", err)
	_, err = db.Query("SELECT ?", math.NaN())
	falla("no admitido", err)

	query("CREATE TABLE tipos (i INT, f FLOAT, d DECIMAL(20,2), b BOOL, t TEXT, n TEXT, j JSON, x BLOB, a DATE)")
	query("INSERT INTO tipos VALUES (?, ?, 123456789012345678.90, ?, ?, ?, ?, ?, ?)",
		-7, 0.5, false, "NULL", nil, `[1,"dos",null]`, []byte{0, 255}, "2024-05-10")
	r := query("SELECT * FROM tipos").Filas[0]
	var lista []any
	if err := json.Unmarshal(r["j"].(json.RawMessage), &lista); err != nil || !reflect.DeepEqual(lista, []any{1.0, "dos", nil}) {
		t.Fatal(lista, err)
	}
	delete(r, "j")
	if esperado := (fila{"i": int64(-7), "f": 0.5, "d": "123456789012345678.90", "b": false, "t": "NULL", "n": nil,
		"x": []byte{0, 255}, "a": "2024-05-10"}); !reflect.DeepEqual(r, esperado) {
		t.Fatal(r)
	}
	query("UPDATE tipos SET f = ?", 1e300)
	filas([]fila{{"f": 1e300}}, "SELECT f FROM tipos")
	raro := "tab\t salto\n comilla \" barra \\ \x01 😀"
	filas([]fila{{"t": raro}}, "SELECT ? AS t", raro)

	// Una instrucción puede no devolver nada
	query("CREATE PROCEDURE nada() BEGIN END")
	filas(nil, "CALL nada()")

	// Un error no corta la conexión
	_, err = db.Query("SELECT * FROM no_existe")
	falla("", err)

	// Más de un trozo cifrado en cada sentido
	largo := strings.Repeat("á", 1000)
	query("CREATE TABLE enormes (n BIGINT)")
	query("INSERT INTO enormes VALUES (?)", int64(9223372036854775807))
	filas([]fila{{"n": int64(9223372036854775807)}}, "SELECT n FROM enormes")

	query("CREATE TABLE largos (id INT PRIMARY KEY, s TEXT)")
	var esperado []fila
	for i := 0; i < 60; i++ {
		query("INSERT INTO largos VALUES (?, ?)", i, largo)
		esperado = append(esperado, fila{"s": largo})
	}
	filas(esperado, "SELECT s FROM largos")
	_, err = db.Query("SELECT id FROM largos WHERE s = ? AND no_existe = 1", strings.Repeat("x", 50_000))
	falla("no_existe", err)

	db.Close()
	_, err = db.Query("SELECT 1")
	falla("", err)
}
