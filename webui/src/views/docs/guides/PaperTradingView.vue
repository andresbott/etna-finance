<script setup lang="ts">
import Card from 'primevue/card'
import Message from 'primevue/message'
</script>

<template>
    <div class="doc-page">
        <Card>
            <template #title>Paper Trading</template>
            <template #content>
                <div class="doc-content">
                    <section>
                        <h3>What is it for?</h3>
                        <p>
                            Paper trading answers the question "what return would I have had?". You
                            enter trades that never happened, on any past date, and etna calculates
                            what they would be worth today. Paper trades never change your accounts,
                            your reports or your net worth.
                        </p>
                        <p>
                            The tool uses the prices, splits and exchange rates of
                            <strong>Market Data</strong>. Add an instrument to the
                            <strong>Stock Market</strong> page first. The tool needs the setting
                            <code>PaperTrading</code>.
                        </p>
                    </section>

                    <section>
                        <h3>Create a scenario</h3>
                        <ol>
                            <li>
                                Open <strong>Paper Trading</strong> and select
                                <strong>New scenario</strong>.
                            </li>
                            <li>
                                Open the tab <strong>Trades</strong>. Select
                                <strong>Trade</strong> for a single buy or sell. The form suggests
                                the closing price of the date, and you can change it.
                            </li>
                            <li>
                                Select <strong>Recurring buy</strong> for a savings plan. It creates
                                one trade per week, month, quarter or year. A buy on a day without a
                                price moves to the next day with one, at most 7 days later.
                            </li>
                        </ol>
                        <p>
                            You can add, edit and delete trades in any order. etna calculates all
                            values again each time. A sell uses the oldest shares first.
                        </p>
                    </section>

                    <section>
                        <h3>Compare ETFs</h3>
                        <p>
                            <strong>Copy</strong> a scenario and choose another instrument to
                            replace an ETF. Each buy keeps its amount and uses the price of the new
                            ETF. Each sell keeps the fraction of the shares that it sold. The main
                            page then shows both scenarios side by side, in your main currency.
                        </p>
                        <p>
                            The chart shows the return so far divided by the money invested so far,
                            at each month end. A line has a gap where a price or an exchange rate is
                            missing.
                        </p>
                    </section>

                    <section>
                        <h3>The annualized return</h3>
                        <p>
                            The annualized return is the internal rate of return: the yearly rate at
                            which your buys would have grown to your sells and the current value.
                            Each buy counts from its own date, so a savings plan compares fairly
                            with a single buy.
                        </p>
                        <p>
                            The column in your main currency also includes the changes of the
                            exchange rate. Use it to compare ETFs in different currencies. There is
                            no annualized return in the first 30 days.
                        </p>
                        <Message severity="info" :closable="false" icon="ti ti-info-circle">
                            The <strong>Investment Portfolio</strong> report calculates its
                            annualized return in a simpler way: it counts all money as invested
                            since the first trade. The two values differ when you bought at several
                            dates.
                        </Message>
                    </section>

                    <section>
                        <h3>Limits</h3>
                        <ul>
                            <li>
                                Dividends, fees and taxes are not counted. An ETF that pays
                                dividends therefore looks worse than one that keeps them.
                            </li>
                            <li>
                                A simulation reaches back only as far as the stored prices and
                                exchange rates. The backfill task loads one year.
                            </li>
                            <li>
                                When a price or a rate is missing, the page shows a dash and the
                                reason. It never shows an estimate.
                            </li>
                        </ul>
                    </section>
                </div>
            </template>
        </Card>
    </div>
</template>

<style src="../doc-content.css"></style>
