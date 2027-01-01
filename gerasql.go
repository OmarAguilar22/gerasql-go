// Package gerasql es el conector de GeraSQL para Go. El protocolo está en docs/como-funciona.md de GeraSQL
package gerasql

import (
	"bufio"
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	saludo   = "GeraSQL/1 json"
	parte    = 0
	conError = 2
	maxTrozo = 16_384
)

// Datos es lo que hace falta para conectar
type Datos struct {
	Host       string
	Port       int
	Huella     string
	ClaveDeRed string
	Usuario    string
	Password   string
}

// Resultado trae las filas de un SELECT o, en lo demás, el mensaje del servidor.
// INT llega como int64, FLOAT como float64, BOOL como bool, JSON como json.RawMessage, BLOB como []byte,
// NULL como nil y lo demás como string
type Resultado struct {
	Filas   []map[string]any
	Mensaje string
}

// Conexion se puede usar desde varias goroutines: atiende una consulta a la vez
type Conexion struct {
	turno       sync.Mutex
	red         net.Conn
	entrada     *bufio.Reader
	delCliente  cipher.AEAD
	delServidor cipher.AEAD
	enviados    uint64
	recibidos   uint64
	sobra       bytes.Buffer
}

// Conectar abre una conexión e inicia sesión
func Conectar(datos Datos) (*Conexion, error) {

	clave, err := base64.StdEncoding.DecodeString(strings.TrimSpace(datos.ClaveDeRed))
	if err != nil || len(clave) != 32 {
		return nil, errors.New("la clave de red no es válida: son 44 caracteres")
	}

	// El certificado no lo firma ninguna autoridad: lo que identifica al servidor es la huella
	configuracion := &tls.Config{
		MinVersion:         tls.VersionTLS13,
		InsecureSkipVerify: true,
		VerifyConnection: func(estado tls.ConnectionState) error {
			recibida := fmt.Sprintf("%x", sha256.Sum256(estado.PeerCertificates[0].Raw))
			if recibida != datos.Huella {
				return errors.New("huella desconocida. La del servidor es " + recibida)
			}
			return nil
		},
	}

	direccion := net.JoinHostPort(datos.Host, strconv.Itoa(datos.Port))
	red, err := tls.DialWithDialer(&net.Dialer{Timeout: 10 * time.Second}, "tcp", direccion, configuracion)
	if err != nil {
		return nil, err
	}

	c := &Conexion{red: red, entrada: bufio.NewReader(red)}
	if err := c.iniciarSesion(clave, datos.Usuario, datos.Password); err != nil {
		red.Close()
		return nil, err
	}
	return c, nil
}

// Query sustituye cada ? del SQL por un valor, ya escapado
func (c *Conexion) Query(sql string, valores ...any) (*Resultado, error) {

	peticion, err := unir(sql, valores)
	if err != nil {
		return nil, err
	}

	c.turno.Lock()
	defer c.turno.Unlock()

	err = c.enviar(peticion)
	var correcta bool
	var texto []byte
	if err == nil {
		correcta, texto, err = c.recibir()
	}
	if err != nil {
		// A medias, la siguiente consulta leería la respuesta de esta
		c.red.Close()
		return nil, err
	}
	if !correcta {
		return nil, errors.New(string(texto))
	}
	return leerResultado(texto)
}

// Close cierra la conexión. Lo que no se confirmó se pierde
func (c *Conexion) Close() error {
	return c.red.Close()
}

func (c *Conexion) iniciarSesion(clave []byte, usuario, password string) error {

	// La segunda capa de cifrado, dentro de TLS
	azar := make([]byte, 64)
	if _, err := rand.Read(azar[:32]); err != nil {
		return err
	}
	if _, err := c.red.Write(azar[:32]); err != nil {
		return err
	}
	if _, err := io.ReadFull(c.entrada, azar[32:]); err != nil {
		return cortada(err)
	}

	var err error
	if c.delCliente, err = cifrador(clave, "cliente", azar); err != nil {
		return err
	}
	if c.delServidor, err = cifrador(clave, "servidor", azar); err != nil {
		return err
	}

	for _, texto := range []string{saludo, usuario, password} {
		if err := c.enviar(texto); err != nil {
			return err
		}
	}

	correcta, texto, err := c.recibir()
	if err != nil {
		return err
	}
	if !correcta && len(texto) == 0 {
		return errors.New("usuario o contraseña incorrectos")
	}
	if !correcta {
		return errors.New(string(texto))
	}
	return nil
}

func cifrador(clave []byte, sentido string, azar []byte) (cipher.AEAD, error) {
	mac := hmac.New(sha256.New, clave)
	mac.Write([]byte(sentido))
	mac.Write(azar)
	bloque, err := aes.NewCipher(mac.Sum(nil))
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(bloque)
}

func nonce(n *uint64) []byte {
	b := binary.BigEndian.AppendUint64(make([]byte, 4, 12), *n)
	*n++
	return b
}

func (c *Conexion) enviar(texto string) error {

	datos := append(binary.BigEndian.AppendUint32(nil, uint32(len(texto))), texto...)

	for len(datos) > 0 {
		n := min(len(datos), maxTrozo)
		trozo := c.delCliente.Seal(nil, nonce(&c.enviados), datos[:n], nil)
		if _, err := c.red.Write(append(binary.BigEndian.AppendUint32(nil, uint32(len(trozo))), trozo...)); err != nil {
			return err
		}
		datos = datos[n:]
	}
	return nil
}

func (c *Conexion) recibir() (bool, []byte, error) {

	var partes []byte

	for {
		clase, err := c.leer(1)
		if err != nil {
			return false, nil, err
		}
		if clase[0] != parte {
			if _, err := c.leer(1); err != nil { // si hay una transacción abierta
				return false, nil, err
			}
			final, err := c.leerTexto()
			if clase[0] == conError {
				return false, final, err
			}
			return true, partes, err
		}
		texto, err := c.leerTexto()
		if err != nil {
			return false, nil, err
		}
		partes = append(partes, texto...)
	}
}

func (c *Conexion) leerTexto() ([]byte, error) {
	largo, err := c.leer(4)
	if err != nil {
		return nil, err
	}
	return c.leer(int(binary.BigEndian.Uint32(largo)))
}

func (c *Conexion) leer(n int) ([]byte, error) {

	for c.sobra.Len() < n {
		largo := make([]byte, 4)
		if _, err := io.ReadFull(c.entrada, largo); err != nil {
			return nil, cortada(err)
		}
		cifrado := make([]byte, binary.BigEndian.Uint32(largo))
		if _, err := io.ReadFull(c.entrada, cifrado); err != nil {
			return nil, cortada(err)
		}
		claro, err := c.delServidor.Open(nil, nonce(&c.recibidos), cifrado, nil)
		if err != nil {
			return nil, err
		}
		c.sobra.Write(claro)
	}
	return bytes.Clone(c.sobra.Next(n)), nil
}

func cortada(err error) error {
	return fmt.Errorf("el servidor cerró la conexión. Si es al conectar, comprueba la clave de red: %w", err)
}

func unir(sql string, valores []any) (string, error) {

	// Los trozos pares están fuera de las comillas: solo ahí un ? es un valor
	trozos := strings.Split(sql, "'")
	total := 0
	for i := 0; i < len(trozos); i += 2 {
		total += strings.Count(trozos[i], "?")
	}
	if total != len(valores) {
		return "", errors.New("el número de ? no coincide con el de valores")
	}

	for i := 0; i < len(trozos); i += 2 {
		partes := strings.Split(trozos[i], "?")
		for j := range partes[1:] {
			texto, err := literal(valores[0])
			if err != nil {
				return "", err
			}
			valores = valores[1:]
			partes[j] += " " + texto + " "
		}
		trozos[i] = strings.Join(partes, "")
	}
	return strings.Join(trozos, "'"), nil
}

func literal(valor any) (string, error) {
	switch v := valor.(type) {
	case nil:
		return "NULL", nil
	case bool, int, int32, int64:
		return fmt.Sprint(v), nil
	case float64:
		if !math.IsNaN(v) && !math.IsInf(v, 0) {
			return strconv.FormatFloat(v, 'g', -1, 64), nil
		}
	case string:
		return "'" + strings.ReplaceAll(v, "'", "''") + "'", nil
	case []byte:
		return `'\x` + hex.EncodeToString(v) + "'", nil
	}
	return "", errors.New("valor no admitido: usa string, int, int32, int64, float64, bool, []byte o nil")
}

// Una línea por valor JSON: las columnas y las filas de un SELECT, o los mensajes de lo demás
func leerResultado(texto []byte) (*Resultado, error) {

	resultado := &Resultado{}
	lineas := bytes.Split(bytes.TrimSuffix(texto, []byte("\n")), []byte("\n"))

	if !bytes.HasPrefix(texto, []byte("[")) {
		for _, linea := range lineas {
			var mensaje string
			if len(linea) > 0 {
				if err := json.Unmarshal(linea, &mensaje); err != nil {
					return nil, err
				}
			}
			resultado.Mensaje += mensaje
		}
		return resultado, nil
	}

	var columnas [][2]string
	if err := json.Unmarshal(lineas[0], &columnas); err != nil {
		return nil, err
	}

	for _, linea := range lineas[1:] {
		var valores []json.RawMessage
		if err := json.Unmarshal(linea, &valores); err != nil {
			return nil, err
		}
		fila := make(map[string]any, len(columnas))
		for i, columna := range columnas {
			valor, err := convertir(valores[i], columna[1])
			if err != nil {
				return nil, err
			}
			fila[columna[0]] = valor
		}
		resultado.Filas = append(resultado.Filas, fila)
	}
	return resultado, nil
}

func convertir(crudo json.RawMessage, tipo string) (any, error) {

	if string(crudo) == "null" {
		return nil, nil
	}

	switch tipo {
	case "JSON":
		return crudo, nil
	case "INT", "BIGINT":
		return strconv.ParseInt(string(crudo), 10, 64)
	case "BLOB":
		var texto string
		if err := json.Unmarshal(crudo, &texto); err != nil {
			return nil, err
		}
		return hex.DecodeString(strings.TrimPrefix(texto, `\x`))
	}

	var valor any
	err := json.Unmarshal(crudo, &valor)
	return valor, err
}
