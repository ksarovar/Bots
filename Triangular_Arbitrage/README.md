# Triangular Arbitrage Bot for Uniswap V2

This is a Go-based research bot designed to detect and optionally execute triangular arbitrage opportunities on Uniswap V2 decentralized exchange (DEX) on the Ethereum blockchain. Triangular arbitrage exploits price inefficiencies across three token pairs in a cycle (e.g., A -> B -> C -> A), where the final amount exceeds the initial input after accounting for fees.

## What is Triangular Arbitrage?

Triangular arbitrage is a trading strategy that takes advantage of price differences between three cryptocurrencies on a DEX. For example, if you start with Token A, swap it for Token B, then B for C, and finally C back to A, you might end up with more A than you started with due to temporary mispricings in the liquidity pools.

The bot simulates these cycles using Uniswap V2's constant product formula (x * y = k) with a 0.3% fee, checking for profitable paths without slippage or gas costs in the simulation.

## Prerequisites

- Go 1.16 or later installed.
- Access to an Ethereum RPC endpoint (e.g., Infura, Alchemy, or your own node). The default is Ankr's free RPC.
- Basic understanding of Ethereum and Uniswap V2.
- For execution: A funded Ethereum wallet with private key (highly risky, not recommended for beginners).

## Configuration

Edit the constants in `main.go`:

- `RPC_URL`: Ethereum RPC endpoint.
- `UNISWAPV2_FACTORY` and `UNISWAPV2_ROUTER`: Contract addresses (default to mainnet Uniswap V2).
- `EXECUTE_TRADES`: Set to `true` to enable trade execution (dangerous, requires private key).
- `PRIVATE_KEY_HEX`: Your wallet's private key (never commit to version control).
- `INPUT_AMOUNT_ETH`: Simulated input amount in ETH (for WETH paths).
- `CSV_OUTPUT`: Filename for opportunity logs.
- `POLL_INTERVAL`: How often to poll reserves (default 8 seconds).
- `WORKERS`: Number of concurrent workers for fetching reserves and evaluating triangles.
- `TOKENS`: Map of token symbols to addresses. Add or remove as needed.

## Step-by-Step Code Explanation

### 1. Imports and Setup
The code imports necessary packages from Go's standard library and `go-ethereum` for blockchain interaction.

### 2. Configuration Constants
Defines RPC, contract addresses, flags, and token list.

### 3. ABIs
Minimal ABI definitions for Uniswap V2 factory, pair, and router contracts.

### 4. Types
- `PairReserves`: Holds pair address, tokens, reserves, and timestamp.
- `Opportunity`: Represents a profitable arbitrage opportunity with path, amounts, and profit.

### 5. Utilities
- `bigIntFromDecimalString`: Converts decimal strings to big.Int for token amounts.
- `getPairAddress`: Queries factory for pair address of two tokens.
- `getReserves`: Fetches reserves and token addresses from a pair contract.
- `getAmountOutUniswapV2`: Calculates output amount using Uniswap V2 formula with 0.3% fee.

### 6. Main Function
- Connects to Ethereum RPC.
- Parses ABIs and binds contracts.
- Prepares token list.
- Creates CSV writer for logging opportunities.
- Discovers all possible pairs and caches them.
- Builds list of triangles (three-token cycles) where all pairs exist.
- Enters polling loop:
  - Fetches reserves for all pairs concurrently.
  - Evaluates each triangle concurrently:
    - Simulates A->B->C->A swaps.
    - Checks if final amount > input (profit).
    - Logs opportunities to console and CSV.
    - Optionally executes trades (disabled by default).

### 7. Execution Function
- `executeArb`: Builds, signs, and sends a transaction to Uniswap V2 router for atomic swaps.
- Includes gas estimation, slippage protection, and deadline.

## Running the Bot

1. Ensure Go is installed and dependencies are available (`go mod tidy`).
2. Edit configuration in `main.go` as needed.
3. Run: `go run main.go`
4. The bot will start polling and log opportunities to console and CSV.

## Output

- **Console**: Prints discovered pairs, triangles, and opportunities with details.
- **CSV (`tri_arb_opportunities.csv`)**: Columns: timestamp, A, B, C, amount_in, amount_out, profit.
- If execution is enabled, transaction hashes are logged.

## Warnings

- **Research Only**: This is for educational/research purposes. Arbitrage opportunities are rare and fleeting.
- **Execution Risks**: Enabling trades can lead to losses due to gas fees, slippage, front-running, or MEV. Test thoroughly on testnets.
- **Private Key Security**: Never expose private keys. Use hardware wallets or secure environments.
- **Legal/Compliance**: Ensure compliance with local laws. DEX trading may have regulatory implications.
- **Gas Costs**: Actual execution incurs gas fees, which may exceed profits.
- **No Guarantees**: The bot does not guarantee profits; markets are volatile.

For improvements, consider adding gas cost estimation in profit calculation, multi-hop paths, or integration with other DEXes.
