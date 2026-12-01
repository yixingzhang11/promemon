package utils

import (
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	trueOutputPath     = "trueoutput"
	producedOutputPath = "producedoutput"
)

type kv struct {
	name string
	val  string
}


type OutputWriter interface {
	AddMetricToBuffer(round int, metricName string, val float64)
	WriteToOutputFileFromBuffer()
	WriteUpdateMessages(num int, rounds int)
	BufferSnifferTarget(ip string, time string)
	WriteTimeOfUpdate(round int, time string)
	WriteSnifferTargets()
}

type TestOutputWriter struct {
	name           string
	file           io.Writer
	// buffer         map[string][]float64
	// buffer         []string
	round          int
	buf            []kv
	header         bool
	bufferMu       sync.Mutex
	filepath       string // Path to a specific file to write to.
	basepath       string // Path to the base testoutput directory
	sniffertargets sync.Map
	metricsPerNode int
}

func (t *TestOutputWriter) WriteTimeOfUpdate(round int, time string) {
	fp := filepath.Join(t.basepath, "latency", t.name)

	file, err := os.OpenFile(fp, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0666)
	if err != nil {
		fmt.Println("WriteTimeOfUpdate: Error in opening latency-file", err)
	}
	defer file.Close()
	_, err = file.WriteString(fmt.Sprintf("%d,%s\n", round, time))
	if err != nil {
		log.Printf("Failed to write to latency-file: %s\n", err)
	}
}

// func (t *TestOutputWriter) WriteToOutputFileFromBuffer() {
// 	t.bufferMu.Lock()
// 	defer t.bufferMu.Unlock()

// 	file, err := os.OpenFile(t.filepath, os.O_APPEND|os.O_WRONLY, 0666)
// 	if err != nil {
// 		fmt.Println("Error writing to output file", err)
// 	}
// 	defer file.Close()

// 	names := make([]string, len(t.buffer))
// 	for name := range t.buffer {
// 		names = append(names, name)
// 	}
// 	sort.Strings(names)

// 	vals := make([]string, 0, len(names)*10)
// 	for i := 0; i < len(names); i++ {
// 		ms := t.buffer[names[i]]
// 		for _, val := range ms {
// 			vals = append(vals, strconv.FormatFloat(val, 'f', -1, 64))
// 		}
// 	}
// 	line := strings.Join(vals, ",")
// 	// All values are written, make newline for next round
// 	if len(names) > 0 {
// 		line += "\n"
// 	}
// 	_, err = file.WriteString(line)
// 	if err != nil {
// 		fmt.Println("Error writing to output file", err)
// 	}
// 	// Clear buffer
// 	t.buffer = make(map[string][]float64, 128)
// }

// func (t *TestOutputWriter) WriteToOutputFileFromBuffer() {
// 	t.bufferMu.Lock()
// 	defer t.bufferMu.Unlock()

// 	file, _ := os.OpenFile(t.filepath, os.O_APPEND|os.O_WRONLY, 0666)
// 	defer file.Close()

// 	file.WriteString(strings.Join(t.buffer, ""))
// 	t.buffer = nil
// }


func (t *TestOutputWriter) WriteToOutputFileFromBuffer() {
	t.bufferMu.Lock()
	defer t.bufferMu.Unlock()

	file, _ := os.OpenFile(t.filepath, os.O_APPEND|os.O_WRONLY, 0666)
	defer file.Close()

	sort.Slice(t.buf, func(i, j int) bool { return t.buf[i].name < t.buf[j].name })

	names := make([]string, 0, len(t.buf))
	vals := make([]string, 0, len(t.buf))
	for _, e := range t.buf {
		names = append(names, e.name)
		vals = append(vals, e.val)
	}

	if !t.header {
		file.WriteString("round," + strings.Join(names, ",") + "\n")
		t.header = true
	}
	file.WriteString(fmt.Sprintf("%d,%s\n", t.round, strings.Join(vals, ",")))

	t.buf = nil
}


// func (t *TestOutputWriter) AddMetricToBuffer(val float64, metricName string) {
// 	t.bufferMu.Lock()
// 	defer t.bufferMu.Unlock()
// 	t.buffer[metricName] = append(t.buffer[metricName], val)
// }

// func (t *TestOutputWriter) AddMetricToBuffer(round int, metricName string, val float64) {
// 	t.bufferMu.Lock()
// 	defer t.bufferMu.Unlock()
// 	t.buffer = append(t.buffer, fmt.Sprintf("%d,%s,%s\n", round, metricName, strconv.FormatFloat(val, 'f', -1, 64)))
// }

func (t *TestOutputWriter) AddMetricToBuffer(round int, metricName string, val float64) {
	t.bufferMu.Lock()
	defer t.bufferMu.Unlock()
	t.round = round
	t.buf = append(t.buf, kv{metricName, strconv.FormatFloat(val, 'f', -1, 64)})
}



func (t *TestOutputWriter) WriteUpdateMessages(num int, baseline int) {
	file, err := os.OpenFile(t.filepath, os.O_APPEND|os.O_WRONLY, 0666)
	if err != nil {
		fmt.Println("Error writing to output file", err)
	}
	defer file.Close()

	current_timestamp := time.Now().Format(time.RFC3339Nano)
	_, err = file.WriteString(fmt.Sprintf("%s, messages: %d, baseline: %d\n", current_timestamp, num, baseline))
	if err != nil {
		log.Printf("Kaos %s\n", err)
	}
}

func (t *TestOutputWriter) BufferSnifferTarget(ip string, time string) {
	t.sniffertargets.Store(ip, time)
}

func (t *TestOutputWriter) WriteSnifferTargets() {
	// Write IP of target to file once its warmed up, with the time warmup was done
	// -> For analysis of pcap file

	//cwd, err := os.Getwd()
	//if err != nil {
	//	log.Println("WriteSnifferTargets: Error getting CWD", err)
	//}

	fp := filepath.Join(t.basepath, "sniffertargets")

	file, err := os.OpenFile(fp, os.O_APPEND|os.O_WRONLY, 0666)
	if err != nil {
		fmt.Println("WriteSnifferTargets: Error in opening file", err)
	}
	defer file.Close()

	t.sniffertargets.Range(func(key any, value any) bool {
		_, err = file.WriteString(fmt.Sprintf("%s,%s\n", key, value))
		if err != nil {
			log.Printf("Error in writing sniffer target to output file %s\n", err)
			return false
		}
		return true
	})

}

func NewTestOutputWriter(isNode bool, base string, filename string) OutputWriter {
	var dir string
	if isNode {
		dir = trueOutputPath
	} else {
		dir = producedOutputPath
	}
	w := &TestOutputWriter{
		name:           filename,
		basepath:       base,
		filepath:       filepath.Join(base, dir, filename),
		// buffer:         make(map[string][]float64, 128),
		sniffertargets: sync.Map{},
	}
	// Create latency folder
	CreateDirectoryIfNotExists(filepath.Join(base, "latency"))
	if filename != "commratio" {
		fs, err := os.Create(filepath.Join(base, "latency", filename))
		if err != nil {
			log.Fatalf("failed to create latency file: %v\n", err)
		}
		fs.Close()
	}

	// Create outputfile
	CreateDirectoryIfNotExists(filepath.Join(base, dir))
	fs2, err := os.Create(filepath.Join(w.basepath, "sniffertargets"))
	if err != nil {
		log.Fatalf("failed to clear sniffertargets: %v\n", err)
	}
	fs2.Close()

	// f, err := os.Create(w.filepath)
	// if err != nil {
	// 	log.Fatalf("failed to create file: %v\n", err)
	// }
	// f.Close()

	if filename == "commratio" {
		f, _ := os.OpenFile(w.filepath, os.O_CREATE|os.O_APPEND, 0666)
		f.Close()
	} else {
		f, _ := os.Create(w.filepath)
		f.Close()
	}

	return w
}

// ----------------------------------------
// Om man ej vill ha nagon output
// type NilOutputWriter struct {
// }

// func (nw *NilOutputWriter) WriteToOutputFileFromBuffer() {
// 	return
// }

// func (nw *NilOutputWriter) AddMetricToBuffer(val float64, metricName string) {
// 	return
// }

// func (nw *NilOutputWriter) WriteUpdateMessages(n int, baseline int) {
// 	return
// }

// func (nw *NilOutputWriter) BufferSnifferTarget(ip string, time string) {
// 	return
// }

// func (nw *NilOutputWriter) WriteSnifferTargets() {
// 	return
// }

// func (nw *NilOutputWriter) NewNilOutputWriter(isNode bool, address string) OutputWriter {
// 	return &NilOutputWriter{}
// }

// func (nw *NilOutputWriter) WriteTimeOfUpdate(round int, time string) {
// 	return
// }
