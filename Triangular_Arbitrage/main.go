// main.go
// Triangular Arbitrage Bot for Uniswap V2
// This program detects triangular arbitrage opportunities on Uniswap V2 by simulating token swaps
// in cycles (A -> B -> C -> A) and logging profitable paths to a CSV file.
// Execution of trades is optional and disabled by default for safety.

package main

import (
	"context"
	"encoding/csv"
	"encoding/hex"
	"fmt"
	"log"
	"math/big"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/accounts/abi/bind"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	ethclient "github.com/ethereum/go-ethereum/ethclient"
)

// ----------------- CONFIG -----------------
// Configuration constants for the bot.
// Adjust these values based on your environment and requirements.
const (
	RPC_URL         = "https://rpc.ankr.com/eth" // Ethereum RPC endpoint (use your own for production)
	UNISWAPV2_FACTORY = "0x5C69bEe701ef814a2B6a3EDD4B1652CB9cc5aA6f" // Uniswap V2 factory contract address
	UNISWAPV2_ROUTER  = "0x7a250d5630B4cF539739dF2C5dAcb4c659F2488D" // Uniswap V2 router contract address (used for trade execution)
	EXECUTE_TRADES    = false // Set to true to enable automatic trade execution (dangerous, requires private key)
	PRIVATE_KEY_HEX   = ""    // Private key for the wallet (leave empty for simulation only; never commit to version control)
	INPUT_AMOUNT_ETH  = "0.1" // Simulated input amount in ETH for arbitrage calculations (assumes 18 decimals)
	CSV_OUTPUT        = "tri_arb_opportunities.csv" // Output file for logging arbitrage opportunities
	POLL_INTERVAL     = 8 * time.Second // Interval between reserve polling rounds
	WORKERS           = 4 // Number of concurrent workers for fetching reserves and evaluating triangles
)

// NOTE: Token list below is prepopulated with common mainnet tokens.
// Replace or extend as required for your target universe.
// Map of token symbols to their contract addresses on Ethereum mainnet.
var TOKENS = map[string]string{
	"WETH": "0xC02aaA39b223FE8D0A0e5C4F27eAD9083C756Cc2", // Wrapped Ether
	"USDC": "0xA0b86991c6218b36c1d19d4a2e9eb0ce3606eb48", // USD Coin
	"DAI":  "0x6B175474E89094C44Da98b954EedeAC495271d0F", // Dai Stablecoin
	"USDT": "0xdAC17F958D2ee523a2206206994597C13D831ec7", // Tether USD
	"WBTC": "0x2260FAC5E5542a773Aa44fBCfeDf7C193bc2C599", // Wrapped Bitcoin
	"FRAX": "0x853d955aCEf822Db058eb8505911ED77F175b99e", // Frax
	"UNI":  "0x1f9840a85d5aF5bf1D1762F925BDADdC4201F984", // Uniswap
	"LINK": "0x514910771AF9Ca656af840dff83E8264EcF986CA", // Chainlink
	"AAVE": "0x7Fc66500c84A76Ad7e9c93437bFc5Ac33E2DDaE9", // Aave
	"SNX":  "0xC011a73ee8576Fb46F5E1c5751cA3B9Fe0af2a6F", // Synthetix Network Token
	"COMP": "0xc00e94Cb662C3520282E6f5717214004A7f26888", // Compound
	"MKR":  "0x9f8F72AA9304c8B593d555F12eF6589cC3A579A2", // Maker
	"SUSHI":"0x6B3595068778DD592e39A122f4f5a5CF09C90fE2", // SushiSwap
	"YFI":  "0x0bc529c00C6401aEF6D220BE8C6Ea1667F6Ad93e", // Yearn Finance
	"CRV":  "0xD533a949740bb3306d119CC777fa900bA034cd52a", // Curve DAO Token
	"BAT":  "0x0D8775F648430679A709E98d2b0Cb6250d2887EF", // Basic Attention Token
	"LDO":  "0x5A98FcBEA516Cf06857215779Fd812CA3beF1B32", // Lido DAO Token
	"APE":  "0x4d224452801ACEd8B2F0aebE155379bb5D594381", // ApeCoin
	"ENS":  "0xC18360217D8F7Ab5e7c516566761Ea12Ce7F9D72", // Ethereum Name Service
	"SHIB": "0x95aD61b0a150d79219dCF64E1E6Cc01f0B64C4cE", // Shiba Inu
	"PEPE": "0x6982508145454Ce325dDbE47a25d4ec3d2311933", // Pepe
	"OP":   "0x4200000000000000000000000000000000000042", // Optimism (bridged)
	"ARB":  "0x912CE59144191C1204E64559FE8253a0e49E6548", // Arbitrum (bridged)
	// Add more tokens as needed
}

// ----------------- ABIs (minimal) -----------------
// Minimal ABI definitions for interacting with Uniswap V2 contracts.
// These are JSON-encoded ABI strings used to call contract functions.
const pairABIJSON = `[{"constant":true,"inputs":[],"name":"getReserves","outputs":[{"internalType":"uint112","name":"_reserve0","type":"uint112"},{"internalType":"uint112","name":"_reserve1","type":"uint112"},{"internalType":"uint32","name":"_blockTimestampLast","type":"uint32"}],"payable":false,"stateMutability":"view","type":"function"},{"constant":true,"inputs":[],"name":"token0","outputs":[{"internalType":"address","name":"","type":"address"}],"payable":false,"stateMutability":"view","type":"function"},{"constant":true,"inputs":[],"name":"token1","outputs":[{"internalType":"address","name":"","type":"address"}],"payable":false,"stateMutability":"view","type":"function"}]`

const factoryABIJSON = `[{"constant":true,"inputs":[{"internalType":"address","name":"","type":"address"},{"internalType":"address","name":"","type":"address"}],"name":"getPair","outputs":[{"internalType":"address","name":"","type":"address"}],"payable":false,"type":"function"}]`

const routerABIJSON = `[
 {"inputs":[{"internalType":"uint256","name":"amountIn","type":"uint256"},{"internalType":"uint256","name":"amountOutMin","type":"uint256"},{"internalType":"address[]","name":"path","type":"address[]"},{"internalType":"address","name":"to","type":"address"},{"internalType":"uint256","name":"deadline","type":"uint256"}],"name":"swapExactTokensForTokens","outputs":[{"internalType":"uint256[]","name":"amounts","type":"uint256[]"}],"stateMutability":"nonpayable","type":"function"}
]`

// ----------------- TYPES -----------------
// Custom types for representing Uniswap V2 pair data and arbitrage opportunities.

// PairReserves holds the current state of a Uniswap V2 liquidity pair.
type PairReserves struct {
	Pair       common.Address // Contract address of the pair
	Token0     common.Address // Address of token0 in the pair
	Token1     common.Address // Address of token1 in the pair
	Reserve0   *big.Int       // Reserve amount of token0
	Reserve1   *big.Int       // Reserve amount of token1
	Timestamp  uint32         // Block timestamp of the last reserves update
}

// Opportunity represents a detected triangular arbitrage opportunity.
type Opportunity struct {
	A        string            // Symbol of starting token
	B        string            // Symbol of intermediate token
	C        string            // Symbol of final token
	Path     [3]common.Address // Addresses of tokens in the path [A, B, C]
	AmountIn *big.Int          // Input amount in wei (for the starting token)
	AmountOut *big.Int         // Output amount after the cycle
	Profit   *big.Int          // Profit in wei (AmountOut - AmountIn)
	Timestamp time.Time        // Time when the opportunity was detected
}

// ----------------- UTILITIES -----------------

// bigIntFromDecimalString converts a decimal string to *big.Int scaled by the given number of decimals.
// This is useful for converting human-readable amounts (e.g., "1.5" ETH) to wei (1.5 * 10^18).
// Example: decimals=18, s="1.5" -> 1.5 * 10^18 as *big.Int
func bigIntFromDecimalString(s string, decimals int) (*big.Int, error) {
	parts := strings.Split(s, ".")
	intPart := parts[0]
	fracPart := ""
	if len(parts) > 1 {
		fracPart = parts[1]
	}
	// Pad the fractional part to match the decimals
	for len(fracPart) < decimals {
		fracPart += "0"
	}
	if len(fracPart) > decimals {
		fracPart = fracPart[:decimals]
	}
	full := intPart + fracPart
	n := new(big.Int)
	_, ok := n.SetString(full, 10)
	if !ok {
		return nil, fmt.Errorf("invalid number: %s", s)
	}
	return n, nil
}

// getPairAddress queries the Uniswap V2 factory contract to get the pair address for two tokens.
// Returns the pair contract address if it exists, or an error if the call fails.
func getPairAddress(factory *bind.BoundContract, a, b common.Address) (common.Address, error) {
	var out []interface{}
	err := factory.Call(nil, &out, "getPair", a, b)
	if err != nil {
		return common.Address{}, err
	}
	if len(out) == 0 {
		return common.Address{}, fmt.Errorf("no output from getPair")
	}
	addr := out[0].(common.Address)
	return addr, nil
}

// getReserves fetches the current reserves, token addresses, and timestamp from a Uniswap V2 pair contract.
// Returns a PairReserves struct with the data, or an error if any call fails.
func getReserves(pairContract *bind.BoundContract) (PairReserves, error) {
	var res PairReserves
	var out []interface{}
	// Get token0 address
	if err := pairContract.Call(nil, &out, "token0"); err != nil {
		return res, err
	}
	res.Token0 = out[0].(common.Address)
	// Get token1 address
	if err := pairContract.Call(nil, &out, "token1"); err != nil {
		return res, err
	}
	res.Token1 = out[0].(common.Address)
	// Get reserves and timestamp
	if err := pairContract.Call(nil, &out, "getReserves"); err != nil {
		return res, err
	}
	// Outputs: reserve0 (uint112), reserve1 (uint112), blockTimestampLast (uint32)
	res.Reserve0 = out[0].(*big.Int)
	res.Reserve1 = out[1].(*big.Int)
	t := out[2].(uint32)
	res.Timestamp = t
	return res, nil
}

// getAmountOutUniswapV2 calculates the output amount for a swap using Uniswap V2's constant product formula with a 0.3% fee.
// Formula: amountOut = (amountIn * 997 * reserveOut) / (reserveIn * 1000 + amountIn * 997)
// Returns 0 if amountIn is 0 or if denominator is 0 (to avoid division by zero).
func getAmountOutUniswapV2(amountIn, reserveIn, reserveOut *big.Int) *big.Int {
	if amountIn.Cmp(big.NewInt(0)) == 0 {
		return big.NewInt(0)
	}
	amountInWithFee := new(big.Int).Mul(amountIn, big.NewInt(997))
	num := new(big.Int).Mul(amountInWithFee, reserveOut)
	den := new(big.Int).Add(new(big.Int).Mul(reserveIn, big.NewInt(1000)), amountInWithFee)
	if den.Cmp(big.NewInt(0)) == 0 {
		return big.NewInt(0)
	}
	return new(big.Int).Div(num, den)
}

// ----------------- MAIN LOGIC -----------------

// main is the entry point of the triangular arbitrage bot.
// It initializes connections, discovers pairs and triangles, and enters a polling loop to detect opportunities.
func main() {
	fmt.Println("Triangular arbitrage research bot (Go) - starting")
	ctx := context.Background()

	// Create Ethereum client connection
	client, err := ethclient.DialContext(ctx, RPC_URL)
	if err != nil {
		log.Fatalf("Failed to dial RPC %s: %v", RPC_URL, err)
	}
	defer client.Close()
	fmt.Println("Connected to RPC:", RPC_URL)

	// Parse ABI definitions for contract interactions
	factoryABI, err := abi.JSON(strings.NewReader(factoryABIJSON))
	if err != nil {
		log.Fatal("factory ABI parse:", err)
	}
	pairABI, err := abi.JSON(strings.NewReader(pairABIJSON))
	if err != nil {
		log.Fatal("pair ABI parse:", err)
	}
	routerABI, err := abi.JSON(strings.NewReader(routerABIJSON))
	if err != nil {
		log.Fatal("router ABI parse:", err)
	}

	// Bind the factory contract for calling its functions
	factoryAddr := common.HexToAddress(UNISWAPV2_FACTORY)
	factoryContract := bind.NewBoundContract(factoryAddr, factoryABI, client, client, client)

	// Prepare token list from the TOKENS map
	var tokenAddrs []common.Address
	var tokenSymbols []string
	for sym, addr := range TOKENS {
		tokenSymbols = append(tokenSymbols, sym)
		tokenAddrs = append(tokenAddrs, common.HexToAddress(addr))
	}
	nTokens := len(tokenAddrs)
	fmt.Printf("Using %d tokens for search\n", nTokens)

	// Compute input amount for simulations (assuming 18 decimals for ETH-like tokens)
	inputAmount, _ := bigIntFromDecimalString(INPUT_AMOUNT_ETH, 18)

	// Set up CSV output for logging arbitrage opportunities
	csvFile, err := os.Create(CSV_OUTPUT)
	if err != nil {
		log.Fatalf("cannot create csv: %v", err)
	}
	csvWriter := csv.NewWriter(csvFile)
	defer func() {
		csvWriter.Flush()
		csvFile.Close()
	}()
	// Write CSV header
	csvWriter.Write([]string{"timestamp","A","B","C","amount_in","amount_out","profit"})

	// Initialize caches and mutex for concurrent access
	var mu sync.Mutex
	pairCache := map[string]common.Address{}         // Cache: key "tokenA_tokenB" -> pair contract address
	reserveCache := map[string]PairReserves{}       // Cache: pairAddr.Hex() -> current reserves data

	// Pre-warm pair addresses for all token pairs by querying the factory
	fmt.Println("Discovering available pairs...")
	for i := 0; i < nTokens; i++ {
		for j := i + 1; j < nTokens; j++ {
			a := tokenAddrs[i]
			b := tokenAddrs[j]
			pairAddr, err := getPairAddress(factoryContract, a, b)
			if err != nil {
				// Non-fatal error, skip this pair
				continue
			}
			if pairAddr == (common.Address{}) {
				// No pair exists for these tokens
				continue
			}
			// Cache the pair address in both directions (since pairs are symmetric)
			key := a.Hex() + "_" + b.Hex()
			pairCache[key] = pairAddr
			revKey := b.Hex() + "_" + a.Hex()
			pairCache[revKey] = pairAddr
			// Debug output
			fmt.Printf("Found pair %s - %s => %s\n", a.Hex(), b.Hex(), pairAddr.Hex())
		}
	}

	// Build a list of all possible triangles (three-token cycles) where all three pairs exist
	type Triangle struct {
		AIdx int // Index of token A in tokenAddrs
		BIdx int // Index of token B
		CIdx int // Index of token C
	}
	var triangles []Triangle
	for i := 0; i < nTokens; i++ {
		for j := 0; j < nTokens; j++ {
			if j == i {
				continue // Skip if same token
			}
			for k := 0; k < nTokens; k++ {
				if k == i || k == j {
					continue // Ensure distinct tokens
				}
				// Check if all three pairs exist: A-B, B-C, C-A
				_, ok1 := pairCache[tokenAddrs[i].Hex()+"_"+tokenAddrs[j].Hex()]
				_, ok2 := pairCache[tokenAddrs[j].Hex()+"_"+tokenAddrs[k].Hex()]
				_, ok3 := pairCache[tokenAddrs[k].Hex()+"_"+tokenAddrs[i].Hex()]
				if ok1 && ok2 && ok3 {
					triangles = append(triangles, Triangle{i, j, k})
				}
			}
		}
	}
	fmt.Printf("Discovered %d candidate triangles\n", len(triangles))

	// Main polling loop: continuously check for arbitrage opportunities
	for {
		start := time.Now()
		// Refresh reserves for all known pairs concurrently to get latest data
		var wg sync.WaitGroup
		sem := make(chan struct{}, WORKERS) // Semaphore to limit concurrent workers
		for _, pAddr := range pairCache {
			pairAddr := pAddr
			wg.Add(1)
			sem <- struct{}{} // Acquire semaphore
			go func() {
				defer wg.Done()
				defer func(){ <-sem }() // Release semaphore
				pc := bind.NewBoundContract(pairAddr, pairABI, client, client, client)
				res, err := getReserves(pc)
				if err != nil {
					// Non-fatal error, skip this pair for this round
					// Uncomment for debugging: fmt.Printf("err reading reserves %s: %v\n", pairAddr.Hex(), err)
					return
				}
				mu.Lock()
				reserveCache[pairAddr.Hex()] = res
				mu.Unlock()
			}()
		}
		wg.Wait() // Wait for all reserve fetches to complete

		// Evaluate all triangles concurrently to find arbitrage opportunities
		opportunities := make(chan Opportunity, 50) // Buffered channel for opportunities
		var evalWg sync.WaitGroup
		triSem := make(chan struct{}, WORKERS) // Semaphore for triangle evaluation workers
		for _, tri := range triangles {
			tri := tri
			evalWg.Add(1)
			triSem <- struct{}{} // Acquire semaphore
			go func() {
				defer evalWg.Done()
				defer func(){ <-triSem }() // Release semaphore
				A := tokenAddrs[tri.AIdx]
				B := tokenAddrs[tri.BIdx]
				C := tokenAddrs[tri.CIdx]

				// Get pair addresses for the three legs of the triangle
				pAB := pairCache[A.Hex()+"_"+B.Hex()]
				pBC := pairCache[B.Hex()+"_"+C.Hex()]
				pCA := pairCache[C.Hex()+"_"+A.Hex()]
				if pAB == (common.Address{}) || pBC == (common.Address{}) || pCA == (common.Address{}) {
					return // Skip if any pair is missing
				}

				mu.Lock()
				resAB, okAB := reserveCache[pAB.Hex()]
				resBC, okBC := reserveCache[pBC.Hex()]
				resCA, okCA := reserveCache[pCA.Hex()]
				mu.Unlock()
				if !okAB || !okBC || !okCA {
					return // Skip if reserves not available
				}

				// Simulate the arbitrage path A -> B -> C -> A
				// Determine reserve orientation based on token0/token1 in each pair
				amountIn := inputAmount

				// Step 1: Swap A -> B via pair pAB
				var rIn, rOut *big.Int
				if strings.EqualFold(resAB.Token0.Hex(), A.Hex()) {
					rIn = resAB.Reserve0  // A is token0, so reserveIn is Reserve0
					rOut = resAB.Reserve1 // B is token1, so reserveOut is Reserve1
				} else {
					rIn = resAB.Reserve1  // A is token1
					rOut = resAB.Reserve0 // B is token0
				}
				amt1 := getAmountOutUniswapV2(amountIn, rIn, rOut)
				if amt1.Cmp(big.NewInt(0)) == 0 { return } // No output, skip

				// Step 2: Swap B -> C via pair pBC
				if strings.EqualFold(resBC.Token0.Hex(), B.Hex()) {
					rIn = resBC.Reserve0
					rOut = resBC.Reserve1
				} else {
					rIn = resBC.Reserve1
					rOut = resBC.Reserve0
				}
				amt2 := getAmountOutUniswapV2(amt1, rIn, rOut)
				if amt2.Cmp(big.NewInt(0)) == 0 { return }

				// Step 3: Swap C -> A via pair pCA
				if strings.EqualFold(resCA.Token0.Hex(), C.Hex()) {
					rIn = resCA.Reserve0
					rOut = resCA.Reserve1
				} else {
					rIn = resCA.Reserve1
					rOut = resCA.Reserve0
				}
				amt3 := getAmountOutUniswapV2(amt2, rIn, rOut)
				if amt3.Cmp(big.NewInt(0)) == 0 { return }

				// Calculate profit: final amount minus initial input
				profit := new(big.Int).Sub(amt3, amountIn)
				// Note: Gas costs are not subtracted here; that's a potential enhancement
				minProfit := big.NewInt(1) // Require at least 1 wei profit
				if profit.Cmp(minProfit) > 0 {
					op := Opportunity{
						A: tokenSymbols[tri.AIdx],
						B: tokenSymbols[tri.BIdx],
						C: tokenSymbols[tri.CIdx],
						Path: [3]common.Address{A, B, C},
						AmountIn: amountIn,
						AmountOut: amt3,
						Profit: profit,
						Timestamp: time.Now(),
					}
					opportunities <- op // Send opportunity to channel
				}
			}()
		}
		evalWg.Wait()
		close(opportunities) // Close channel after all evaluations are done

		// Process and log all found opportunities
		found := 0
		for op := range opportunities {
			found++
			fmt.Printf("OPP: %s -> %s -> %s | in=%s out=%s profit=%s\n",
				op.A, op.B, op.C, op.AmountIn.String(), op.AmountOut.String(), op.Profit.String())
			// Write to CSV
			csvWriter.Write([]string{op.Timestamp.Format(time.RFC3339), op.A, op.B, op.C, op.AmountIn.String(), op.AmountOut.String(), op.Profit.String()})
			csvWriter.Flush()

			// Optional: Execute the arbitrage trade (disabled by default for safety)
			if EXECUTE_TRADES {
				err := executeArb(client, routerABI, op)
				if err != nil {
					fmt.Println("Execution error:", err)
				}
			}
		}
		if found == 0 {
			fmt.Println("No opportunities this round")
		} else {
			fmt.Printf("Found %d opportunities this round\n", found)
		}

		// Sleep for the remaining interval time
		elapsed := time.Since(start)
		if elapsed < POLL_INTERVAL {
			time.Sleep(POLL_INTERVAL - elapsed)
		}
	}
}

// ----------------- EXECUTION PLACEHOLDER -----------------

// executeArb builds, signs, and sends a transaction to the Uniswap V2 router to execute the arbitrage swaps atomically.
// WARNING: This is a placeholder implementation. Do not use in production without thorough testing, gas cost calculations, and security audits.
// Requires a configured private key and EXECUTE_TRADES set to true.
func executeArb(client *ethclient.Client, routerABI abi.ABI, op Opportunity) error {
	if PRIVATE_KEY_HEX == "" {
		return fmt.Errorf("private key not configured")
	}

	// Derive public address from private key
	priv, err := crypto.HexToECDSA(strings.TrimPrefix(PRIVATE_KEY_HEX, "0x"))
	if err != nil {
		return fmt.Errorf("invalid private key: %w", err)
	}
	pub := crypto.PubkeyToAddress(priv.PublicKey)
	fmt.Println("Preparing tx from", pub.Hex())

	// Calculate minimum output with slippage protection (1% slippage)
	slippageNumer := big.NewInt(99)
	slippageDenom := big.NewInt(100)
	amountOutMin := new(big.Int).Mul(op.AmountOut, slippageNumer)
	amountOutMin = amountOutMin.Div(amountOutMin, slippageDenom)

	// Prepare swap parameters
	path := []common.Address{op.Path[0], op.Path[1], op.Path[2]} // Swap path: A -> B -> C
	deadline := big.NewInt(time.Now().Add(300 * time.Second).Unix()) // 5-minute deadline

	// Encode function call data
	inputs := []interface{}{op.AmountIn, amountOutMin, path, pub, deadline}
	data, err := routerABI.Pack("swapExactTokensForTokens", inputs...)
	if err != nil {
		return fmt.Errorf("abi pack: %w", err)
	}

	// Get transaction parameters
	nonce, err := client.PendingNonceAt(context.Background(), pub)
	if err != nil {
		return fmt.Errorf("nonce: %w", err)
	}
	gasPrice, err := client.SuggestGasPrice(context.Background())
	if err != nil {
		return fmt.Errorf("gas price: %w", err)
	}

	// Estimate gas limit
	routerAddr := common.HexToAddress(UNISWAPV2_ROUTER)
	callMsg := ethereum.CallMsg{
		From: pub,
		To:   &routerAddr,
		Data: data,
	}
	gasLimit, err := client.EstimateGas(context.Background(), callMsg)
	if err != nil {
		fmt.Println("⚠️ Gas estimation failed, using default 800000:", err)
		gasLimit = 800000 // Fallback gas limit
	}

	// Create and sign the transaction
	tx := types.NewTransaction(nonce, routerAddr, big.NewInt(0), gasLimit, gasPrice, data)
	chainID, err := client.NetworkID(context.Background())
	if err != nil {
		return fmt.Errorf("chain id: %w", err)
	}
	signedTx, err := types.SignTx(tx, types.NewEIP155Signer(chainID), priv)
	if err != nil {
		return fmt.Errorf("sign tx: %w", err)
	}

	// Send the transaction
	err = client.SendTransaction(context.Background(), signedTx)
	if err != nil {
		return fmt.Errorf("send tx: %w", err)
	}

	fmt.Println("✅ Sent tx:", signedTx.Hash().Hex())
	return nil
}


// The following types and methods are helpers for gas estimation compatibility.
// They adapt to the ethclient.EstimateGas interface without importing additional packages.

// ethereumCallMsg is a simple wrapper for call message data.
type ethereumCallMsg struct {
	From common.Address
	To   *common.Address
	Data []byte
}

func (m *ethereumCallMsg) toCallMsg() ethereumCall {
	return ethereumCall{From: m.From, To: m.To, Data: m.Data}
}

// ethereumCall wraps call data to satisfy the EstimateGas interface.
type ethereumCall struct {
	From common.Address
	To   *common.Address
	Data []byte
}

// Interface methods for ethereumCall
func (c ethereumCall) FromAddr() common.Address { return c.From }
func (c ethereumCall) ToAddr() *common.Address { return c.To }
func (c ethereumCall) GasPrice() *big.Int      { return nil }
func (c ethereumCall) Value() *big.Int         { return nil }
func (c ethereumCall) Gas() uint64             { return 0 }
func (c ethereumCall) DataBytes() []byte       { return c.Data }

// toCallMsgForEstimate converts to a map for gas estimation (alternative interface).
func (c ethereumCall) toCallMsgForEstimate() map[string]interface{} {
	m := make(map[string]interface{})
	m["from"] = c.From.Hex()
	if c.To != nil {
		m["to"] = c.To.Hex()
	}
	m["data"] = "0x" + hex.EncodeToString(c.Data)
	return m
}
