package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strconv"

	"talon/internal/market"
	"talon/internal/strategy"
)

var ErrStrategyTransfer = errors.New("invalid strategy exchange document")

const strategyTransferFormat = "talon.strategy"

var portableSymbol = regexp.MustCompile(`^[\p{L}\p{N}]{1,48}$`)

type StrategyInstrumentKey struct {
	Venue    string      `json:"venue"`
	Kind     market.Kind `json:"kind"`
	Symbol   string      `json:"symbol"`
	AssetKey string      `json:"asset_key"`
}

type StrategyTransfer struct {
	Format      string                  `json:"format"`
	Schema      int                     `json:"schema"`
	Name        string                  `json:"name"`
	Tree        strategy.Tree           `json:"tree"`
	Instruments []StrategyInstrumentKey `json:"instruments,omitempty"`
}

func (store *Store) ExportStrategy(ctx context.Context, id int64) (StrategyTransfer, error) {
	rule, err := scanRule(store.db.QueryRowContext(ctx, ruleSelect+` WHERE r.id=?`, id))
	if err != nil {
		return StrategyTransfer{}, err
	}
	transfer := StrategyTransfer{Format: strategyTransferFormat, Schema: 1, Name: rule.Name, Tree: rule.Tree}
	for _, instrument := range rule.Tree.InstrumentIDs {
		var ref StrategyInstrumentKey
		if err := store.db.QueryRowContext(ctx, `SELECT v.code,i.kind,i.symbol,a.asset_key FROM instrument i
			JOIN venue v ON v.id=i.venue_id JOIN asset a ON a.id=i.asset_id WHERE i.id=?`, instrument).
			Scan(&ref.Venue, &ref.Kind, &ref.Symbol, &ref.AssetKey); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return StrategyTransfer{}, transferError("包含已不存在的静态交易对，无法安全导出")
			}
			return StrategyTransfer{}, err
		}
		transfer.Instruments = append(transfer.Instruments, ref)
	}
	transfer.Tree.InstrumentIDs = nil
	if _, err := validateStrategyTransfer(transfer); err != nil {
		return StrategyTransfer{}, err
	}
	return transfer, nil
}

func (store *Store) ImportStrategy(ctx context.Context, transfer StrategyTransfer, now int64) (StrategyRule, error) {
	tree, err := validateStrategyTransfer(transfer)
	if err != nil {
		return StrategyRule{}, err
	}
	var saved StrategyRule
	err = transact(ctx, store.db, func(tx *sql.Tx) error {
		for index, ref := range transfer.Instruments {
			var id int64
			err := tx.QueryRowContext(ctx, `SELECT i.id FROM instrument i JOIN venue v ON v.id=i.venue_id JOIN asset a ON a.id=i.asset_id
				WHERE v.code=? AND i.kind=? AND i.symbol=? AND a.asset_key=?`, ref.Venue, ref.Kind, ref.Symbol, ref.AssetKey).Scan(&id)
			if errors.Is(err, sql.ErrNoRows) {
				return transferError(fmt.Sprintf("本地目录未找到交易对 %s/%s，请先刷新目录，不会导入部分策略", ref.Kind, ref.Symbol))
			}
			if err != nil {
				return err
			}
			tree.InstrumentIDs[index] = strconv.FormatInt(id, 10)
		}
		id, err := insertStrategyDraft(ctx, tx, transfer.Name, tree, now)
		if err != nil {
			return err
		}
		saved, err = scanRule(tx.QueryRowContext(ctx, ruleSelect+` WHERE r.id=?`, id))
		return err
	})
	return saved, err
}

func validateStrategyTransfer(transfer StrategyTransfer) (strategy.Tree, error) {
	tree := transfer.Tree
	if transfer.Format != strategyTransferFormat || transfer.Schema != 1 || !ValidRuleName(transfer.Name) || len(tree.InstrumentIDs) != 0 || len(transfer.Instruments) > 100 || (tree.Scope == "static") != (len(transfer.Instruments) > 0) {
		return strategy.Tree{}, transferError("不支持的文件格式、版本、名称或交易对范围")
	}
	seen := make(map[StrategyInstrumentKey]struct{}, len(transfer.Instruments))
	for index, ref := range transfer.Instruments {
		if _, duplicate := seen[ref]; duplicate || ref.Venue != "binance" || (ref.Kind != market.Spot && ref.Kind != market.Perpetual) || !portableSymbol.MatchString(ref.Symbol) || ref.AssetKey == "" || len(ref.AssetKey) > 128 {
			return strategy.Tree{}, transferError("交易对标识无效或重复")
		}
		seen[ref] = struct{}{}
		tree.InstrumentIDs = append(tree.InstrumentIDs, strconv.Itoa(index+1))
	}
	if err := strategy.Validate(tree); err != nil {
		return strategy.Tree{}, transferError(err.Error())
	}
	return tree, nil
}

func transferError(reason string) error { return fmt.Errorf("%w: %s", ErrStrategyTransfer, reason) }
