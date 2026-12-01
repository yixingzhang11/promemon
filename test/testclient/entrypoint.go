package test

func Start() {
	tc := createTestClientFromArgs()
	tc.Run()
}

func Spawn(bindAddress string, dataset string, colStart int, numberOfCols int) {
	tc := createTestClientFromOptions(
		withColumns(colStart, numberOfCols),
		withDataset(dataset),
		withHTTPAddr(bindAddress),
	)
	tc.Run()
}
