package main

import "testing"

func BenchmarkCompileLibrary(b *testing.B) {
	l, err := defaults()
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for n := 0; n < b.N; n++ {
		if _, e := compile(l); e != nil {
			b.Fatal(e)
		}
	}
}
