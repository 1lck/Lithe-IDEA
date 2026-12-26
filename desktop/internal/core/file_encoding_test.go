package core

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestFileEncodingSharedFixtures(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("editor/file-encoding-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name                 string
			Encoding             string
			Text                 string
			BytesHex             string
			HasBom               bool
			AutoDetectedEncoding *string
		}
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	client := NewClient()
	for _, c := range fixture.Cases {
		t.Run(c.Name, func(t *testing.T) {
			want, err := hex.DecodeString(c.BytesHex)
			if err != nil {
				t.Fatal(err)
			}
			encoded, err := client.EncodeFileText(testContext(t), c.Text, c.Encoding, nil)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(encoded.Bytes, want) || encoded.Encoding != c.Encoding || encoded.HasBOM != c.HasBom {
				t.Fatalf("encoded = %x %s %v, want %x", encoded.Bytes, encoded.Encoding, encoded.HasBOM, want)
			}
			decoded, err := client.DecodeFileBytes(testContext(t), want, c.Encoding)
			if err != nil {
				t.Fatal(err)
			}
			if decoded.Text != c.Text || decoded.HasBOM != c.HasBom || decoded.Lossy {
				t.Fatalf("decoded = %+v", decoded)
			}
			if c.AutoDetectedEncoding != nil {
				detected, err := client.DecodeFileBytes(testContext(t), want, "")
				if err != nil {
					t.Fatal(err)
				}
				if detected.Encoding != *c.AutoDetectedEncoding || detected.Text != c.Text {
					t.Fatalf("detected = %+v, want %s", detected, *c.AutoDetectedEncoding)
				}
			}
		})
	}
}

// The typed reply path must agree with ordinary Execute, including error classification.
func TestFileEncodingResponse(t *testing.T) {
	type ordinaryEncoded encodedFileResponse
	for _, wire := range []string{
		`{"ok":true,"data":{"text":"中\r\n","bytes":"5LitDQo=","encoding":"utf-8","hasBom":true,"lossy":true,"identity":"abc"}}`,
		`{"ok":true,"data":null}`, `{"ok":true}`, `{"ok":true,"data":`,
		`{"ok":false,"data":{},"error":{"code":"encoding_unmappable","details":"offset"}}`,
	} {
		var decoded decodedFileResponse
		var want DecodedFile
		gotErr := decodeResponse(t.Context(), "text.decode", []byte(wire), &decoded)
		wantErr := decodeResponse(t.Context(), "text.decode", []byte(wire), &want)
		if DecodedFile(decoded) != want || !reflect.DeepEqual(gotErr, wantErr) {
			t.Fatalf("decode %s: (%+v, %v), want (%+v, %v)", wire, decoded, gotErr, want, wantErr)
		}
		var encoded encodedFileResponse
		var ordinary ordinaryEncoded
		gotErr = decodeResponse(t.Context(), "text.encode", []byte(wire), &encoded)
		wantErr = decodeResponse(t.Context(), "text.encode", []byte(wire), &ordinary)
		if !reflect.DeepEqual(ordinaryEncoded(encoded), ordinary) || !reflect.DeepEqual(gotErr, wantErr) {
			t.Fatalf("encode %s: (%+v, %v), want (%+v, %v)", wire, encoded, gotErr, ordinary, wantErr)
		}
	}
}

func TestEncodeFileTextReportsUnmappableCharacter(t *testing.T) {
	_, err := NewClient().EncodeFileText(testContext(t), "A😀", "gbk", nil)
	details, ok := IsEncodingUnmappable(err)
	if !ok || details == "" {
		t.Fatalf("err = %v, details = %q", err, details)
	}
}
