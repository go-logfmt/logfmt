package logfmt

import (
	"bufio"
	"bytes"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
)

type kv struct {
	k, v []byte
}

func (s kv) String() string {
	return fmt.Sprintf("{k:%q v:%q}", s.k, s.v)
}

func TestDecoder_scan(t *testing.T) {
	defaultDecoder := func(s string) *Decoder { return NewDecoder(strings.NewReader(s)) }
	tests := []struct {
		data string
		dec  func(string) *Decoder
		want [][]kv
	}{
		{
			data: "",
			dec:  defaultDecoder,
			want: nil,
		},
		{
			data: "\n\n",
			dec:  defaultDecoder,
			want: [][]kv{nil, nil},
		},
		{
			data: `x= `,
			dec:  defaultDecoder,
			want: [][]kv{{{[]byte("x"), nil}}},
		},
		{
			data: `y=`,
			dec:  defaultDecoder,
			want: [][]kv{{{[]byte("y"), nil}}},
		},
		{
			data: `y`,
			dec:  defaultDecoder,
			want: [][]kv{{{[]byte("y"), nil}}},
		},
		{
			data: `y=f`,
			dec:  defaultDecoder,
			want: [][]kv{{{[]byte("y"), []byte("f")}}},
		},
		{
			data: "y=\"\\tf\"",
			dec:  defaultDecoder,
			want: [][]kv{{{[]byte("y"), []byte("\tf")}}},
		},
		{
			data: "a=1\n",
			dec:  defaultDecoder,
			want: [][]kv{{{[]byte("a"), []byte("1")}}},
		},
		{
			data: `a=1 b="bar" ƒ=2h3s r="esc\t" d x=sf   `,
			dec:  defaultDecoder,
			want: [][]kv{{
				{[]byte("a"), []byte("1")},
				{[]byte("b"), []byte("bar")},
				{[]byte("ƒ"), []byte("2h3s")},
				{[]byte("r"), []byte("esc\t")},
				{[]byte("d"), nil},
				{[]byte("x"), []byte("sf")},
			}},
		},
		{
			data: "y=f\ny=g",
			dec:  defaultDecoder,
			want: [][]kv{
				{{[]byte("y"), []byte("f")}},
				{{[]byte("y"), []byte("g")}},
			},
		},
		{
			data: "y=f  \n\x1e y=g",
			dec:  defaultDecoder,
			want: [][]kv{
				{{[]byte("y"), []byte("f")}},
				{{[]byte("y"), []byte("g")}},
			},
		},
		{
			data: "y= d y=g",
			dec:  defaultDecoder,
			want: [][]kv{{
				{[]byte("y"), nil},
				{[]byte("d"), nil},
				{[]byte("y"), []byte("g")},
			}},
		},
		{
			data: "y=\"f\"\ny=g",
			dec:  defaultDecoder,
			want: [][]kv{
				{{[]byte("y"), []byte("f")}},
				{{[]byte("y"), []byte("g")}},
			},
		},
		{
			data: "y=\"f\\n\"y=g",
			dec:  defaultDecoder,
			want: [][]kv{{
				{[]byte("y"), []byte("f\n")},
				{[]byte("y"), []byte("g")},
			}},
		},
		{
			data: strings.Repeat(`y=f `, 5),
			dec:  func(s string) *Decoder { return NewDecoderSize(strings.NewReader(s), 21) },
			want: [][]kv{{
				{[]byte("y"), []byte("f")},
				{[]byte("y"), []byte("f")},
				{[]byte("y"), []byte("f")},
				{[]byte("y"), []byte("f")},
				{[]byte("y"), []byte("f")},
			}},
		},
	}

	for _, test := range tests {
		var got [][]kv
		dec := test.dec(test.data)

		for dec.ScanRecord() {
			var kvs []kv
			for dec.ScanKeyval() {
				k := dec.Key()
				v := dec.Value()
				if k != nil {
					kvs = append(kvs, kv{k, v})
				}
			}
			got = append(got, kvs)
		}
		if err := dec.Err(); err != nil {
			t.Errorf("got err: %v", err)
		}
		if !reflect.DeepEqual(got, test.want) {
			t.Errorf("\n  in: %q\n got: %+v\nwant: %+v", test.data, got, test.want)
		}
	}
}

func TestDecoderSize_lineLength(t *testing.T) {
	for name, ending := range map[string]string{"LF": "\n", "CRLF": "\r\n", "EOF": ""} {
		t.Run(name, func(t *testing.T) {
			tests := []struct {
				name  string
				value string
				err   error
			}{
				{name: "under", value: "v"},
				{name: "at", value: "\u00e9"},
				{name: "over", value: "\u00e9x", err: bufio.ErrTooLong},
			}
			for _, test := range tests {
				t.Run(test.name, func(t *testing.T) {
					dec := NewDecoderSize(strings.NewReader("k=1\nk="+test.value+ending), 4)
					if !dec.ScanRecord() {
						t.Fatalf("scanning first record: %v", dec.Err())
					}
					if test.err != nil {
						if dec.ScanRecord() || dec.Err() != test.err {
							t.Fatalf("scanning oversized record: got %v, want %v", dec.Err(), test.err)
						}
						return
					}
					if !dec.ScanRecord() || !dec.ScanKeyval() {
						t.Fatalf("scanning second record: %v", dec.Err())
					}
					if got := string(dec.Value()); got != test.value {
						t.Errorf("got value %q, want %q", got, test.value)
					}
					if dec.ScanRecord() || dec.Err() != nil {
						t.Fatalf("want end of input, got %v", dec.Err())
					}
				})
			}
		})
	}
}

func TestDecoder_errors(t *testing.T) {
	tests := []struct {
		data string
		dec  func(string) *Decoder
		want error
	}{
		{
			data: "a=1\nb=2",
			dec: func(s string) *Decoder {
				dec := NewDecoderSize(strings.NewReader(s), 1)
				return dec
			},
			want: bufio.ErrTooLong,
		},
	}

	for _, test := range tests {
		dec := test.dec(test.data)

		for dec.ScanRecord() {
			for dec.ScanKeyval() {
			}
		}
		if diff := cmp.Diff(test.want, dec.Err(), cmpopts.EquateErrors()); diff != "" {
			t.Errorf("%#v: Decoder.Err() value mismatch (-want,+got):\n%s", test.data, diff)
		}
	}
}

func TestDecoder_SyntaxError(t *testing.T) {
	defaultDecoder := func(s string) *Decoder { return NewDecoder(strings.NewReader(s)) }
	tests := []struct {
		data string
		dec  func(string) *Decoder
		want error
	}{
		{
			data: "a=1\n=bar",
			dec:  defaultDecoder,
			want: &SyntaxError{Msg: "unexpected '='", Line: 2, Pos: 1},
		},
		{
			data: "a=1\n\"k\"=bar",
			dec:  defaultDecoder,
			want: &SyntaxError{Msg: "unexpected '\"'", Line: 2, Pos: 1},
		},
		{
			data: "a=1\nk\"ey=bar",
			dec:  defaultDecoder,
			want: &SyntaxError{Msg: "unexpected '\"'", Line: 2, Pos: 2},
		},
		{
			data: "a=1\nk=b\"ar",
			dec:  defaultDecoder,
			want: &SyntaxError{Msg: "unexpected '\"'", Line: 2, Pos: 4},
		},
		{
			data: "a=1\nk=b =ar",
			dec:  defaultDecoder,
			want: &SyntaxError{Msg: "unexpected '='", Line: 2, Pos: 5},
		},
		{
			data: "a==",
			dec:  defaultDecoder,
			want: &SyntaxError{Msg: "unexpected '='", Line: 1, Pos: 3},
		},
		{
			data: "a=1\nk=b=ar",
			dec:  defaultDecoder,
			want: &SyntaxError{Msg: "unexpected '='", Line: 2, Pos: 4},
		},
		{
			data: "a=\"1",
			dec:  defaultDecoder,
			want: &SyntaxError{Msg: "unterminated quoted value", Line: 1, Pos: 5},
		},
		{
			data: "a=\"1\\",
			dec:  defaultDecoder,
			want: &SyntaxError{Msg: "unterminated quoted value", Line: 1, Pos: 6},
		},
		{
			data: "a=\"\\t1",
			dec:  defaultDecoder,
			want: &SyntaxError{Msg: "unterminated quoted value", Line: 1, Pos: 7},
		},
		{
			data: "a=\"\\u1\"",
			dec:  defaultDecoder,
			want: &SyntaxError{Msg: "invalid quoted value", Line: 1, Pos: 8},
		},
		{
			data: "a\ufffd=bar",
			dec:  defaultDecoder,
			want: &SyntaxError{Msg: "invalid key", Line: 1, Pos: 5},
		},
		{
			data: "\x80=bar",
			dec:  defaultDecoder,
			want: &SyntaxError{Msg: "invalid key", Line: 1, Pos: 2},
		},
		{
			data: "\x80",
			dec:  defaultDecoder,
			want: &SyntaxError{Msg: "invalid key", Line: 1, Pos: 2},
		},
	}

	for _, test := range tests {
		dec := test.dec(test.data)

		for dec.ScanRecord() {
			for dec.ScanKeyval() {
			}
		}

		switch got := dec.Err().(type) {
		case nil:
			t.Errorf("%#v: dec.Err() == nil, want: *SyntaxError", test.data)
		case *SyntaxError:
			if diff := cmp.Diff(test.want, got); diff != "" {
				t.Errorf("%#v: dec.Err() mismatch (-want,+got):\n%s", test.data, diff)
			}
		default:
			t.Errorf("%#v: dec.Err().(type) == %T, want: *SyntaxError", test.data, got)
		}
	}
}

func TestDecoder_decode_encode(t *testing.T) {
	tests := []struct {
		in, out string
	}{
		{"", ""},
		{"\n", "\n"},
		{"\n  \n", "\n\n"},
		{
			"a=1\nb=2\n",
			"a=1\nb=2\n",
		},
		{
			"a=1 b=\"bar\" ƒ=2h3s r=\"esc\\t\" d x=sf   ",
			"a=1 b=bar ƒ=2h3s r=\"esc\\t\" d= x=sf\n",
		},
	}

	for _, test := range tests {
		dec := NewDecoder(strings.NewReader(test.in))
		buf := bytes.Buffer{}
		enc := NewEncoder(&buf)

		var err error
	loop:
		for dec.ScanRecord() && err == nil {
			for dec.ScanKeyval() {
				if dec.Key() == nil {
					continue
				}
				if err = enc.EncodeKeyval(dec.Key(), dec.Value()); err != nil {
					break loop
				}
			}
			enc.EndRecord()
		}
		if err == nil {
			err = dec.Err()
		}
		if err != nil {
			t.Errorf("got err: %v", err)
		}
		if got, want := buf.String(), test.out; got != want {
			t.Errorf("\n got: %q\nwant: %q", got, want)
		}
	}
}
