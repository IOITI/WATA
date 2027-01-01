# Portfolios

Put two to four strategies on one account, and see whether together they fall less deep than the best of them alone.

<!-- pages: /backtests/portfolios -->

A strategy that wins on straight days loses on flat ones. Beside another that does the opposite, the account rises more
smoothly. A **portfolio** says what two to four of your [configurations](configurations.md) would have made on one account,
each on its share of it.

> [!IMPORTANT]
> This is a study. WATA trades one strategy an index: you cannot switch a portfolio on. Nothing here runs a backtest nor
> trades: the page reads the runs your configurations already have.

## Try one

1. In the menu, under **Backtests**, open **Portfolios**, then choose **Try a portfolio**.
2. Under **Configurations**, pick two to four. Each needs a finished run.
3. Give each its share of the account. **Even shares** makes them equal. What you leave under 100 % stays in cash.
4. Say what the account **Starts with**.
5. Read the result below. It follows each change you make.
6. If it deserves it, choose **Keep it** and give it a name.

Only the sessions that all of them tested count. Two strategies with three months in common say more than four with two
weeks.

The shares are put back every morning: whatever yesterday made, each strategy starts the day on its part of the whole
account.

## Read it

**Can it be believed?** comes first, as for a run:

| Check | It passes when |
| --- | --- |
| Enough sessions | They have 20 sessions in common or more, and 30 trades |
| Its members, each alone | Each member's own run [can be believed](read-a-result.md#can-it-be-believed) |
| Losing on different days | No two of them go together by more than 0.5, nor take the same trades |
| A smoother account | Its worst fall is less deep than that of its best member alone |
| Against its best member alone | It makes more, by more than chance |

A portfolio counted in an [experiment](experiments.md) has one more: it must also earn without the days that gave the idea.
One with a member run on made-up turbos has another, **What was recorded**, which always stays open.

The comparison with the best member is the hardest. Most good portfolios leave it open: they make about as much as their
best member and fall less deep, which is already what you were looking for. It fails only when the portfolio makes less, by
more than chance.

Then:

- **Together, and each alone** sets the whole beside each member, as if that member had had the whole account.
- **Do they lose on the same days?** takes them two by two: what one made on the sessions the other lost. Two strategies
  that lose together are one strategy, twice as large.
- **On which sessions** splits the result by [kind of day](market-days.md).
- **One day limit for all of them** shows what a single limit would change for the whole account, once you have filled in
  **Day’s loss limit for all** or **Day’s target for all**. It is an approximation: the trades opened after the limit are
  taken out, those open at that moment go on to their own end, and no run is made again.

Say that your first strategy made +14 % with a worst fall of −9 %. Half and half with a second one, the account makes +12 %
with a worst fall of −5 %. You give up 2 points, and the account falls nearly half as deep: that is what a portfolio is for.

> [!WARNING]
> The figures take a share of what each run made with a whole account. A small account cannot always follow: with turbos at
> 10 €, half of 1,000 € buys 49 of them, and half of 30 € buys none.

## Find a second strategy

You have one strategy, and want the one that would complement it.

1. Open its configuration, and choose **What would complement it?**. It is in the menu of a run's page too.
2. WATA looks at every other configuration that has 15 sessions or more in common with yours. It ranks them by what they
   made on the sessions that yours did not win.
3. Read the column **Later ones**. The rank was made on the earlier sessions alone; these chose nothing. **Held later**,
   beside a name, is what you want to see. It can rest on five sessions only: luck is not ruled out.
4. **Try the two** opens them as a portfolio, half and half.

Configurations that take the same trades as yours are left out, since they complement nothing. So are those run only on
[made-up turbos](start-a-backtest.md#recorded-turbos-or-made-up-ones), unless you switch **Those run on made-up turbos too**
on.

> [!TIP]
> The best of forty candidates is partly lucky. Keep the portfolio, then let the days to come judge it, before you believe
> that the second strategy mends the first.

## Keep it, and follow it

A kept portfolio is made of its configurations, not of their runs. When a configuration gets a newer run,
[each evening](configurations.md#make-it-again-each-evening) for example, the figures of the portfolio follow.

- **Its account** changes what it starts with and its day limit.
- **Try other shares** opens the same strategies to try another split. Other shares make another portfolio, and another try.
- **Remove** takes it out of the list. The configurations and their runs stay.

When you keep one, **Count it in** ties it to an [experiment](experiments.md). It then counts there as many tries as the
candidates it was chosen among. Once the experiment is concluded, WATA can judge the portfolio on the days that follow.

## When it doesn't work

| What you see | What it means |
| --- | --- |
| **No session in common** | No day was tested by all of them: make their runs again over the same days |
| “The shares come to … over the whole account” | Lower one of them: together they are 100 % at most |
| **Not checked whole**, beside a member | Its own run has a check open. Most often, it was never [stressed](sweeps-and-robustness.md#stress-it) |
| “Nothing against it so far; one check is still open” | Most often, one of its members is not checked whole, or the portfolio makes neither more nor less than its best member |
| **Cannot be read** | A configuration has no finished run left: make one again |
| A session is missing | It is in the [lock box](experiments.md#the-lock-box), or one of the strategies did not test it |
