package workflow

import (
	"context"
	"testing"
)

func TestMockGolden(t *testing.T) {
	got, err := (Mock{}).Execute(context.Background(), "AEGIS immutable material")
	if err != nil {
		t.Fatal(err)
	}
	const want = "sha256:93723cf03e3116bdf2b8b16a649de30683050f5afd72eb0a8bd22e84a7c8be97"
	if got != want {
		t.Fatalf("Mock.Execute() = %q, want %q", got, want)
	}
}

func TestMockHonorsCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := (Mock{}).Execute(ctx, "body"); err == nil {
		t.Fatal("Mock.Execute() succeeded with canceled context")
	}
}

func BenchmarkMock(b *testing.B) {
	ctx := context.Background()
	const body = "AEGIS immutable material"
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := (Mock{}).Execute(ctx, body); err != nil {
			b.Fatal(err)
		}
	}
}
