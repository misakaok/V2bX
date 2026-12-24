package conf

import (
	"fmt"
	"log"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

func (p *Conf) Watch(filePath, xDnsPath string, sDnsPath string, reload func()) error {
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return fmt.Errorf("new watcher error: %s", err)
	}
	var reloadMu sync.Mutex
	go func() {
		var pre time.Time
		defer watcher.Close()
		for {
			select {
			case e, ok := <-watcher.Events:
				if !ok {
					return
				}
				if e.Has(fsnotify.Chmod) {
					continue
				}
				if pre.Add(10 * time.Second).After(time.Now()) {
					continue
				}
				pre = time.Now()
				go func(eventName string) {
					time.Sleep(5 * time.Second)
					reloadMu.Lock()
					defer reloadMu.Unlock()

					base := filepath.Base(strings.TrimSuffix(eventName, "~"))
					switch {
					case xDnsPath != "" && base == filepath.Base(xDnsPath):
						log.Println("Xray DNS file changed, reloading...")
					case sDnsPath != "" && base == filepath.Base(sDnsPath):
						log.Println("Sing config file changed, reloading...")
					default:
						log.Println("config file changed, reloading...")
					}

					newConf := New()
					if err := newConf.LoadFromPath(filePath); err != nil {
						log.Printf("reload config error (keeping current config): %s", err)
						return
					}
					*p = *newConf
					reload()
					log.Println("reload config success")
				}(e.Name)
			case err, ok := <-watcher.Errors:
				if !ok {
					return
				}
				if err != nil {
					log.Printf("File watcher error: %s", err)
				}
			}
		}
	}()
	err = watcher.Add(filePath)
	if err != nil {
		return fmt.Errorf("watch file error: %s", err)
	}
	if xDnsPath != "" {
		err = watcher.Add(xDnsPath)
		if err != nil {
			return fmt.Errorf("watch dns file error: %s", err)
		}
	}
	if sDnsPath != "" {
		err = watcher.Add(sDnsPath)
		if err != nil {
			return fmt.Errorf("watch sing config file error: %s", err)
		}
	}
	return nil
}
