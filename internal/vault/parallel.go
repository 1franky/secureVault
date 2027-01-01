package vault

import (
	"context"
	"runtime"
	"sync"

	"github.com/1franky/secureVault/internal/files"
)

// maxWorkers limita los archivos que se procesan a la vez.
const maxWorkers = 8

// parallel ejecuta work con cada elemento que feed entrega a send, varios a la vez.
// Se detiene con el primer error, que devuelve cuando ya no queda nada en marcha.
//
// send espera a que haya un trabajador libre, así que feed no se adelanta. Los
// avisos de progreso llegan de uno en uno.
func parallel[T any](ctx context.Context, feed func(send func(T) error) error, work func(context.Context, T) error) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	if report := files.Progress(ctx); report != nil {
		var mu sync.Mutex
		ctx = files.WithProgress(ctx, func(n int) {
			mu.Lock()
			defer mu.Unlock()
			report(n)
		})
	}

	queue := make(chan T)
	var wg sync.WaitGroup
	for range min(runtime.GOMAXPROCS(0), maxWorkers) {
		wg.Go(func() {
			for item := range queue {
				if ctx.Err() != nil {
					continue
				}
				if err := work(ctx, item); err != nil {
					cancel(err)
				}
			}
		})
	}
	err := feed(func(item T) error {
		select {
		case queue <- item:
			return nil
		case <-ctx.Done():
			return context.Cause(ctx)
		}
	})
	if err != nil {
		cancel(err)
	}
	close(queue)
	wg.Wait()
	return context.Cause(ctx)
}
